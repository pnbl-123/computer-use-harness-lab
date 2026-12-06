package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestPlaygroundSavesSubmittedNote(t *testing.T) {
	// 1. Tạo server và thư mục tạm để kiểm tra thao tác Save độc lập với trình duyệt.
	// 2. Gửi ghi chú có xuống dòng để kiểm tra chuẩn hóa và lưu đúng nội dung.
	// 3. Thử nội dung sai và file thiếu để bảo đảm bộ kiểm chứng không nhận nhầm thành công.
	runDir := t.TempDir()
	server := newPlaygroundServer(runDir)
	defer server.Close()

	response, err := http.PostForm(server.URL+"/save", url.Values{"text": {"Xin chào\r\nGo & <browser>"}})
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("save returned HTTP %d", response.StatusCode)
	}
	if err := verifyNote(runDir, "Xin chào\nGo & <browser>"); err != nil {
		t.Fatal(err)
	}
	if err := verifyNote(runDir, "different note"); err == nil {
		t.Fatal("verification accepted incorrect contents")
	}
	if err := verifyNote(t.TempDir(), "missing note"); err == nil {
		t.Fatal("verification accepted a missing file")
	}
}

func TestModelReceivesImageTaskAndHistory(t *testing.T) {
	// 1. Tạo ảnh và API giả lập để kiểm tra request mà không gọi model có phí.
	// 2. Kiểm tra ngữ cảnh, ảnh, contract và giới hạn để xác nhận dữ liệu gửi đi đúng.
	// 3. Trả phản hồi mẫu rồi kiểm tra nội dung cùng usage để xác nhận dữ liệu nhận về đúng.
	var screenshot bytes.Buffer
	if err := png.Encode(&screenshot, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer test-key" {
			t.Error("model request is missing its method or authentication")
		}
		var request struct {
			Model     string `json:"model"`
			MaxTokens int    `json:"max_tokens"`
			Messages  []struct {
				Role    string          `json:"role"`
				Content json.RawMessage `json:"content"`
			} `json:"messages"`
			ResponseFormat struct {
				Type string `json:"type"`
			} `json:"response_format"`
			Reasoning struct {
				Enabled *bool `json:"enabled"`
			} `json:"reasoning"`
			Provider struct {
				RequireParameters bool   `json:"require_parameters"`
				Sort              string `json:"sort"`
			} `json:"provider"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		if request.Model != "test-model" || request.MaxTokens != 96 || request.ResponseFormat.Type != "json_object" || len(request.Messages) != 2 {
			t.Error("incorrect model, token limit, JSON contract, or message count")
		}
		if request.Reasoning.Enabled == nil || *request.Reasoning.Enabled || !request.Provider.RequireParameters || request.Provider.Sort != "price" {
			t.Error("OpenRouter reasoning or provider options are incorrect")
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		var content []struct {
			Type     string `json:"type"`
			Text     string `json:"text"`
			ImageURL struct {
				URL string `json:"url"`
			} `json:"image_url"`
		}
		if err := json.Unmarshal(request.Messages[1].Content, &content); err != nil || len(content) != 2 {
			t.Error("expected text and image in the model observation")
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		if !strings.Contains(content[0].Text, "save my note") || !strings.Contains(content[0].Text, "previous click failed") {
			t.Error("task or feedback missing from context")
		}
		encoded := strings.TrimPrefix(content[1].ImageURL.URL, "data:image/png;base64,")
		decoded, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil || !bytes.Equal(decoded, screenshot.Bytes()) {
			t.Error("screenshot changed in transit")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"provider":"test-provider","usage":{"prompt_tokens":10,"completion_tokens":3,"total_tokens":13,"cost":0.000012},"choices":[{"message":{"content":"{\"type\":\"done\"}"}}]}`))
	}))
	defer server.Close()
	cfg := config{model: "test-model", endpoint: server.URL, apiKey: "test-key", maxTokens: 96}
	result, err := modelDecision(context.Background(), server.Client(), cfg, "save my note", []string{"previous click failed"}, screenshot.Bytes())
	if err != nil || result.Content != `{"type":"done"}` {
		t.Fatalf("unexpected decision: %q, %v", result.Content, err)
	}
	if result.Usage.PromptTokens != 10 || result.Usage.CompletionTokens != 3 || result.Usage.TotalTokens != 13 || result.Usage.CostUSD == nil || *result.Usage.CostUSD != 0.000012 || result.Usage.Provider != "test-provider" {
		t.Fatalf("usage missing from response: %+v", result.Usage)
	}
}

func TestModelRequestFailures(t *testing.T) {
	for _, test := range []struct {
		name   string
		status int
		body   string
	}{
		{"provider_error", http.StatusTooManyRequests, `{"error":"rate limited"}`},
		{"invalid_response", http.StatusOK, `not JSON`},
		{"missing_choice", http.StatusOK, `{"choices":[]}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = w.Write([]byte(test.body))
			}))
			defer server.Close()
			_, err := modelDecision(context.Background(), server.Client(), config{endpoint: server.URL}, "task", nil, nil)
			if err == nil {
				t.Fatal("model error was accepted as a decision")
			}
		})
	}
}

func TestReadAPIKeyPrefersEnvironment(t *testing.T) {
	dotenv := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(dotenv, []byte("OPENROUTER_API_KEY=file-key\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OPENROUTER_API_KEY", " env-key ")
	key, err := readAPIKey(dotenv)
	if err != nil || key != "env-key" {
		t.Fatalf("environment key was not preferred: key=%q err=%v", key, err)
	}
}

func TestReadAPIKeyParsesQuotedDotenvValue(t *testing.T) {
	for _, test := range []struct {
		name string
		line string
		want string
	}{
		{"single_quoted_export", "export OPENROUTER_API_KEY = 'file-key'", "file-key"},
		{"double_quoted", `OPENROUTER_API_KEY="file-key"`, "file-key"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("OPENROUTER_API_KEY", "")
			dotenv := filepath.Join(t.TempDir(), ".env")
			if err := os.WriteFile(dotenv, []byte("# comment\nOTHER=value\n"+test.line+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			key, err := readAPIKey(dotenv)
			if err != nil || key != test.want {
				t.Fatalf("dotenv key parse failed: key=%q err=%v", key, err)
			}
		})
	}
}

func TestReadAPIKeyMissingOrMalformed(t *testing.T) {
	t.Setenv("OPENROUTER_API_KEY", "")
	if _, err := readAPIKey(filepath.Join(t.TempDir(), "missing.env")); err == nil || !strings.Contains(err.Error(), "OPENROUTER_API_KEY") {
		t.Fatalf("missing key should explain how to configure it: %v", err)
	}
	dotenv := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(dotenv, []byte(`OPENROUTER_API_KEY="secret-value`), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := readAPIKey(dotenv)
	if err == nil || !strings.Contains(err.Error(), "malformed") || strings.Contains(err.Error(), "secret-value") {
		t.Fatalf("malformed key should fail without echoing value: %v", err)
	}
}

// Opt in with CUA_TEST_BROWSER=1; optionally override CUA_TEST_CHROME.
// Each case uses the real run loop in a temporary directory.
func TestBrowserHarness(t *testing.T) {
	// 1. Chuẩn bị Chrome, thư mục tạm và API giả lập để thử vòng chạy thật mà không trả phí model.
	// 2. Chạy các tình huống thành công, phục hồi lỗi, done quá sớm và hết số bước.
	// 3. Đối chiếu lỗi trả về, log, ảnh và file để xác nhận cả luồng chạy lẫn kết quả.
	chrome := os.Getenv("CUA_TEST_CHROME")
	if os.Getenv("CUA_TEST_BROWSER") != "1" && chrome == "" {
		t.Skip("use make test-browser to run browser integration checks")
	}
	workingDir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	temporaryDir := t.TempDir()
	if err := os.Chdir(temporaryDir); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(workingDir) }()
	t.Setenv("OPENROUTER_API_KEY", "test-key")
	// Scripted API responses test parsing, feedback, and keyboard execution.
	// These responses are fixtures, not decisions from a real AI model.
	responses := []string{
		`not JSON`,
		`{"type":"click","x":-1,"y":220}`,
		`{"type":"click","x":200,"y":220}`,
		`{"type":"type","text":"Hello World"}`,
		`{"type":"key","key":"Tab"}`,
		`{"type":"key","key":"Enter"}`,
		`{"type":"wait"}`,
		`{"type":"done"}`,
	}
	var responseCount atomic.Int32
	modelServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		decision := `{"type":"done"}`
		if r.URL.Path == "/recover" {
			index := int(responseCount.Add(1)) - 1
			if index < len(responses) {
				decision = responses[index]
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": decision}}}})
	}))
	defer modelServer.Close()

	for _, test := range []struct {
		name        string
		args        []string
		wantError   string
		noteMatches bool
	}{
		{"mock_saves_unicode_multiline", []string{"-text", "Xin chào\nGo & <browser>"}, "", true},
		{"model_recovers_and_uses_keyboard", []string{"-mode", "openrouter", "-endpoint", modelServer.URL + "/recover"}, "", true},
		{"done_requires_saved_file", []string{"-mode", "openrouter", "-endpoint", modelServer.URL}, "done_but_note_verification_failed", false},
		{"limit_is_failure_even_after_save", []string{"-max-steps", "3"}, "max_steps_reached", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			args := append([]string{"-chrome", chrome, "-timeout", "30s"}, test.args...)
			err := run(context.Background(), args)
			if test.wantError == "" && err != nil {
				t.Fatal(err)
			}
			if test.wantError != "" && (err == nil || !strings.Contains(err.Error(), test.wantError)) {
				t.Fatalf("expected %s, got %v", test.wantError, err)
			}
			runDirs, err := filepath.Glob("runs/*")
			if err != nil || len(runDirs) == 0 {
				t.Fatal("no run artifacts")
			}
			latest := runDirs[len(runDirs)-1]
			logBytes, err := os.ReadFile(filepath.Join(latest, "events.jsonl"))
			if err != nil {
				t.Fatal(err)
			}
			lines := bytes.Split(bytes.TrimSpace(logBytes), []byte("\n"))
			for _, line := range lines {
				var event struct {
					Event       string
					Observation string
				}
				if err := json.Unmarshal(line, &event); err != nil {
					t.Fatal(err)
				}
				if event.Event == "decision" {
					if event.Observation == "" {
						t.Fatal("decision is missing its observation reference")
					}
					if _, err := os.Stat(filepath.Join(latest, event.Observation)); err != nil {
						t.Fatal(err)
					}
				}
			}
			var final struct {
				Event   string
				Success bool
			}
			if err := json.Unmarshal(lines[len(lines)-1], &final); err != nil {
				t.Fatal(err)
			}
			if final.Event != "termination" || final.Success != (test.wantError == "") {
				t.Fatalf("incorrect termination: %s", lines[len(lines)-1])
			}
			_, statErr := os.Stat(filepath.Join(latest, "note.txt"))
			if (statErr == nil) != test.noteMatches {
				t.Fatalf("unexpected saved-file state: %v", statErr)
			}
		})
	}
}
