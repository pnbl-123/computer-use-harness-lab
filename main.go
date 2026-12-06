package main

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"html"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"
)

//go:embed playground.html
var playgroundHTML []byte

const (
	viewportWidth  = 900
	viewportHeight = 600
	maxAPIResponse = 1 << 20
	maxNoteBytes   = 64 << 10
)

type config struct {
	mode      string
	chrome    string
	headless  bool
	text      string
	maxSteps  int
	maxTokens int
	timeout   time.Duration
	model     string
	endpoint  string
	apiKey    string
}

type action struct {
	Type   string `json:"type"`
	X      int    `json:"x,omitempty"`
	Y      int    `json:"y,omitempty"`
	Text   string `json:"text,omitempty"`
	Key    string `json:"key,omitempty"`
	Reason string `json:"reason,omitempty"`
}

type apiRequest struct {
	Model          string           `json:"model"`
	Messages       []apiMessage     `json:"messages"`
	MaxTokens      int              `json:"max_tokens"`
	ResponseFormat responseFormat   `json:"response_format"`
	Reasoning      reasoningOptions `json:"reasoning"`
	Provider       providerOptions  `json:"provider"`
}

type apiMessage struct {
	Role    string `json:"role"`
	Content any    `json:"content"`
}

type responseFormat struct {
	Type string `json:"type"`
}

type reasoningOptions struct {
	Enabled bool `json:"enabled"`
}

type providerOptions struct {
	RequireParameters bool   `json:"require_parameters"`
	Sort              string `json:"sort,omitempty"`
}

type modelResult struct {
	Content string
	Usage   modelUsage
}

type modelUsage struct {
	PromptTokens     int      `json:"prompt_tokens"`
	CompletionTokens int      `json:"completion_tokens"`
	TotalTokens      int      `json:"total_tokens"`
	CostUSD          *float64 `json:"cost"`
	Provider         string   `json:"provider"`
}

type apiResponse struct {
	Provider string     `json:"provider"`
	Usage    modelUsage `json:"usage"`
	Choices  []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
}

func main() {
	// 1. Theo dõi tín hiệu dừng để có thể hủy lượt chạy bằng Ctrl+C.
	// 2. Chạy harness và trả exit code lỗi để terminal nhận biết thất bại.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil && !errors.Is(err, flag.ErrHelp) {
		log.Printf("FAIL: %v", err)
		os.Exit(1)
	}
}

func run(parent context.Context, args []string) error {
	// 1. Đọc cấu hình và đặt deadline để giới hạn lượt chạy.
	// 2. Chuẩn bị thư mục, log và yêu cầu để lưu đủ bằng chứng kiểm tra lại.
	// 3. Mở trang thử nghiệm trong trình duyệt riêng để có trạng thái ban đầu rõ ràng.
	// 4. Lặp quan sát → quyết định → thực thi; ghi phản hồi để model chọn bước tiếp theo.
	// 5. Đọc file kết quả để xác nhận thành công độc lập với lời báo done.
	// 6. Ghi lý do kết thúc và chi phí để biết lượt chạy đạt gì, tốn bao nhiêu.
	cfg, err := parseConfig(args)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(parent, cfg.timeout)
	defer cancel()

	if err := os.MkdirAll("runs", 0o755); err != nil {
		return fmt.Errorf("create runs directory: %w", err)
	}
	runDir, err := os.MkdirTemp("runs", time.Now().UTC().Format("20060102T150405.000000000Z")+"-")
	if err != nil {
		return fmt.Errorf("create run directory: %w", err)
	}
	logFile, err := os.Create(filepath.Join(runDir, "events.jsonl"))
	if err != nil {
		return fmt.Errorf("create event log: %w", err)
	}
	defer logFile.Close()
	encoder := json.NewEncoder(logFile)
	writeEvent := func(event map[string]any) error {
		// 1. Gắn thời gian và ghi JSONL để truy lại diễn biến theo từng sự kiện.
		// 2. Đồng bộ xuống đĩa để giữ các sự kiện đã ghi nếu lượt chạy bị gián đoạn.
		event["time"] = time.Now().UTC().Format(time.RFC3339Nano)
		if err := encoder.Encode(event); err != nil {
			return err
		}
		return logFile.Sync()
	}
	defer func() {
		fmt.Printf("Run directory: %s\n", runDir)
	}()

	// Native textarea form submission represents line breaks as CRLF.
	expectedText := strings.ReplaceAll(strings.ReplaceAll(cfg.text, "\r\n", "\n"), "\r", "\n")
	task := "Use the browser to enter the exact text " + strconvQuote(expectedText) + " in the note field and save it."
	if err := writeEvent(map[string]any{"event": "start", "mode": cfg.mode, "task": task, "model": cfg.model, "max_steps": cfg.maxSteps, "max_tokens": cfg.maxTokens, "timeout": cfg.timeout.String(), "viewport": []int{viewportWidth, viewportHeight}}); err != nil {
		return fmt.Errorf("write start event: %w", err)
	}
	var totalCost float64
	costComplete := true
	fail := func(reason string, cause error) error {
		// 1. Kiểm tra file để biết kết quả thực tế ngay cả khi lượt chạy gặp lỗi.
		// 2. Ghi kết quả, lý do dừng và chi phí để giữ bằng chứng của lần thất bại.
		// 3. Trả cả lỗi gốc lẫn lỗi ghi log để phía gọi biết những gì đã hỏng.
		verifyErr := verifyNote(runDir, expectedText)
		verification := map[string]any{"event": "final_verification", "note_path": filepath.Join(runDir, "note.txt"), "note_matches": verifyErr == nil}
		if verifyErr != nil {
			verification["verification_error"] = verifyErr.Error()
		}
		logErr := writeEvent(verification)
		termination := map[string]any{"event": "termination", "reason": reason, "success": false}
		if cfg.mode == "openrouter" {
			termination["reported_model_cost_usd"] = totalCost
			termination["cost_complete"] = costComplete
		}
		logErr = errors.Join(logErr, writeEvent(termination))
		failure := error(errors.New(reason))
		if cause != nil {
			failure = fmt.Errorf("%s: %w", reason, cause)
		}
		if cfg.mode == "openrouter" {
			fmt.Printf("Reported model cost: $%.6f USD (complete=%t)\n", totalCost, costComplete)
		}
		return errors.Join(failure, logErr)
	}

	server := newPlaygroundServer(runDir)
	defer server.Close()

	chromePath, err := findChrome(cfg.chrome)
	if err != nil {
		return fail("browser_not_found", err)
	}
	if err := writeEvent(map[string]any{"event": "browser", "executable": chromePath}); err != nil {
		return fail("browser_log_failed", err)
	}
	allocOpts := append([]chromedp.ExecAllocatorOption{}, chromedp.DefaultExecAllocatorOptions[:]...)
	allocOpts = append(allocOpts, chromedp.Flag("headless", cfg.headless), chromedp.WindowSize(viewportWidth, viewportHeight), chromedp.ExecPath(chromePath))
	browserCtx, browserCancel := chromedp.NewExecAllocator(ctx, allocOpts...)
	defer browserCancel()
	browserCtx, tabCancel := chromedp.NewContext(browserCtx)
	defer tabCancel()
	if err := chromedp.Run(browserCtx,
		chromedp.EmulateViewport(viewportWidth, viewportHeight),
		chromedp.Navigate(server.URL),
	); err != nil {
		return fail("browser_start_failed", err)
	}

	client := &http.Client{Timeout: 45 * time.Second}
	history := make([]string, 0, cfg.maxSteps)
	var previousObservation []byte
	observationName := ""
	terminatedByDone := false
	terminationReason := "max_steps_reached"
	for step := 1; step <= cfg.maxSteps; step++ {
		if err := ctx.Err(); err != nil {
			terminationReason = "timeout_or_cancelled"
			return fail(terminationReason, err)
		}
		if previousObservation == nil {
			previousObservation, err = capture(browserCtx)
			if err != nil {
				return fail("observation_failed", err)
			}
			if err := saveObservation(runDir, step, previousObservation, writeEvent); err != nil {
				return fail("observation_log_failed", err)
			}
			observationName = fmt.Sprintf("observation-%02d.png", step)
		}

		var raw string
		var decision action
		if cfg.mode == "mock" {
			decision = mockDecision(step, expectedText)
			decisionBytes, err := json.Marshal(decision)
			if err != nil {
				return fail("mock_decision_encode_failed", err)
			}
			raw = string(decisionBytes)
		} else {
			result, modelErr := modelDecision(ctx, client, cfg, task, history, previousObservation)
			err = modelErr
			if err != nil {
				costComplete = false
				if logErr := writeEvent(map[string]any{"event": "model_error", "step": step, "error": err.Error()}); logErr != nil {
					return fail("model_error_log_failed", logErr)
				}
				return fail("model_request_failed", err)
			}
			raw = result.Content
			if result.Usage.CostUSD == nil {
				costComplete = false
			} else {
				totalCost += *result.Usage.CostUSD
			}
			if logErr := writeEvent(map[string]any{"event": "model_usage", "step": step, "usage": result.Usage}); logErr != nil {
				return fail("model_usage_log_failed", logErr)
			}
			if err := json.Unmarshal([]byte(raw), &decision); err != nil {
				if logErr := writeEvent(map[string]any{"event": "decision", "step": step, "observation": observationName, "raw": raw, "parse_error": err.Error()}); logErr != nil {
					return fail("decision_log_failed", logErr)
				}
				history = append(history, fmt.Sprintf("Step %d: invalid JSON decision %q. Error: %v", step, raw, err))
				continue
			}
		}
		if err := ctx.Err(); err != nil {
			return fail("timeout_or_cancelled", err)
		}
		if err := writeEvent(map[string]any{"event": "decision", "step": step, "observation": observationName, "raw": raw, "action": decision}); err != nil {
			return fail("decision_log_failed", err)
		}
		if decision.Type == "done" {
			terminatedByDone = true
			terminationReason = "model_done"
			history = append(history, fmt.Sprintf("Step %d: done. Reason: %s", step, decision.Reason))
			break
		}

		actionResult, actionErr := executeAction(browserCtx, decision)
		resultEvent := map[string]any{"event": "action_result", "step": step, "action": decision, "result": actionResult}
		if actionErr != nil {
			resultEvent["error"] = actionErr.Error()
		}
		if err := writeEvent(resultEvent); err != nil {
			return fail("action_log_failed", err)
		}
		if ctx.Err() != nil {
			return fail("timeout_or_cancelled", ctx.Err())
		}
		historyEntry := fmt.Sprintf("Step %d: action=%s result=%s", step, raw, actionResult)
		if actionErr != nil {
			historyEntry += " error=" + actionErr.Error()
		}
		history = append(history, historyEntry)
		if actionErr == nil {
			if err := waitContext(ctx, 150*time.Millisecond); err != nil {
				return fail("timeout_or_cancelled", err)
			}
		}
		previousObservation, err = capture(browserCtx)
		if err != nil {
			return fail("observation_failed", err)
		}
		if err := saveObservation(runDir, step+1, previousObservation, writeEvent); err != nil {
			return fail("observation_log_failed", err)
		}
		observationName = fmt.Sprintf("observation-%02d.png", step+1)
	}

	verifyErr := verifyNote(runDir, expectedText)
	verified := verifyErr == nil
	verification := map[string]any{"event": "final_verification", "note_path": filepath.Join(runDir, "note.txt"), "note_matches": verified}
	if verifyErr != nil {
		verification["verification_error"] = verifyErr.Error()
	}
	if err := writeEvent(verification); err != nil {
		return fmt.Errorf("write final verification: %w", err)
	}
	success := terminatedByDone && verified
	if !terminatedByDone {
		terminationReason = "max_steps_reached"
	} else if !verified {
		terminationReason = "done_but_note_verification_failed"
	}
	termination := map[string]any{"event": "termination", "reason": terminationReason, "success": success}
	if cfg.mode == "openrouter" {
		termination["reported_model_cost_usd"] = totalCost
		termination["cost_complete"] = costComplete
	}
	if err := writeEvent(termination); err != nil {
		return fmt.Errorf("write termination event: %w", err)
	}
	if cfg.mode == "openrouter" {
		fmt.Printf("Reported model cost: $%.6f USD (complete=%t)\n", totalCost, costComplete)
	}
	if !success {
		return fmt.Errorf("%s (model_done=%t, note_matches=%t)", terminationReason, terminatedByDone, verified)
	}
	fmt.Println("PASS: note.txt matches the requested text and the model finished.")
	return nil
}

func parseConfig(args []string) (config, error) {
	// 1. Đọc các cờ trên CLI với giá trị mặc định để người dùng có thể thử tinh chỉnh.
	// 2. Kiểm tra tham số và giới hạn để phát hiện cấu hình sai trước khi mở trình duyệt.
	// 3. Chỉ lấy API key ở chế độ OpenRouter để mock chạy được mà không cần key.
	var cfg config
	fs := flag.NewFlagSet("computer-use-harness", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.StringVar(&cfg.mode, "mode", "mock", "decision source: mock or openrouter")
	fs.StringVar(&cfg.chrome, "chrome", "", "override the automatically detected Chrome/Chromium executable")
	fs.BoolVar(&cfg.headless, "headless", true, "run browser without a window")
	fs.StringVar(&cfg.text, "text", "Hello World", "exact note content to save")
	fs.IntVar(&cfg.maxSteps, "max-steps", 12, "maximum observe/decide/action steps")
	fs.IntVar(&cfg.maxTokens, "max-tokens", 256, "maximum generated tokens per model decision")
	fs.DurationVar(&cfg.timeout, "timeout", 2*time.Minute, "overall run deadline")
	fs.StringVar(&cfg.model, "model", "deepseek/deepseek-v4.1-flash-1017", "OpenRouter model ID")
	fs.StringVar(&cfg.endpoint, "endpoint", "https://openrouter.ai/api/v1/chat/completions", "OpenRouter Chat Completions endpoint")
	if err := fs.Parse(args); err != nil {
		return cfg, err
	}
	if fs.NArg() != 0 {
		return cfg, fmt.Errorf("unexpected positional arguments: %s", strings.Join(fs.Args(), " "))
	}
	if cfg.mode != "mock" && cfg.mode != "openrouter" {
		return cfg, fmt.Errorf("-mode must be mock or openrouter")
	}
	if cfg.maxSteps < 1 {
		return cfg, fmt.Errorf("-max-steps must be at least 1")
	}
	if cfg.maxTokens < 1 {
		return cfg, fmt.Errorf("-max-tokens must be at least 1")
	}
	if cfg.timeout <= 0 {
		return cfg, fmt.Errorf("-timeout must be positive")
	}
	if cfg.text == "" {
		return cfg, fmt.Errorf("-text must not be empty")
	}
	if len(cfg.text) > maxNoteBytes {
		return cfg, fmt.Errorf("-text must be at most %d bytes", maxNoteBytes)
	}
	parsed, err := url.ParseRequestURI(cfg.endpoint)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return cfg, fmt.Errorf("-endpoint must be an absolute http or https URL")
	}
	if cfg.mode == "openrouter" {
		cfg.apiKey, err = readAPIKey(".env")
		if err != nil {
			return cfg, err
		}
	}
	return cfg, nil
}

func findChrome(override string) (string, error) {
	// 1. Ưu tiên đường dẫn người dùng truyền để có thể chủ động chọn trình duyệt.
	// 2. Tìm bản cài thông thường trước, rồi tìm Chromium trong cache Playwright.
	// 3. Báo cách cấu hình nếu không tìm thấy, thay vì để lỗi khởi động khó hiểu.
	if override != "" {
		path, err := exec.LookPath(override)
		if err != nil {
			return "", fmt.Errorf("cannot use -chrome %q: %w", override, err)
		}
		return path, nil
	}
	for _, candidate := range []string{
		"google-chrome", "google-chrome-stable", "chromium", "chromium-browser",
		"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
		"/Applications/Chromium.app/Contents/MacOS/Chromium",
	} {
		if path, err := exec.LookPath(candidate); err == nil {
			return path, nil
		}
	}
	if cacheDir, err := os.UserCacheDir(); err == nil {
		for _, relativePattern := range []string{
			"ms-playwright/chromium-*/chrome-mac-*/Google Chrome for Testing.app/Contents/MacOS/Google Chrome for Testing",
			"ms-playwright/chromium-*/chrome-linux*/chrome",
		} {
			matches, _ := filepath.Glob(filepath.Join(cacheDir, relativePattern))
			for index := len(matches) - 1; index >= 0; index-- {
				if path, err := exec.LookPath(matches[index]); err == nil {
					return path, nil
				}
			}
		}
	}
	return "", errors.New("Chrome/Chromium not found; install Chrome or pass -chrome /path/to/browser")
}

func newPlaygroundServer(runDir string) *httptest.Server {
	// 1. Đăng ký GET để trình duyệt có trang ghi chú làm môi trường tương tác.
	// 2. Đăng ký POST để thao tác Save tạo file thật và trang xác nhận.
	// 3. Mở server loopback ở cổng tự chọn để mỗi lượt chạy có địa chỉ cục bộ riêng.
	mux := http.NewServeMux()
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(playgroundHTML)
	})
	mux.HandleFunc("POST /save", func(w http.ResponseWriter, r *http.Request) {
		// 1. Đọc form có giới hạn và chuẩn hóa xuống dòng để nội dung so sánh nhất quán.
		// 2. Lưu note.txt để harness có kết quả thực tế kiểm chứng độc lập.
		// 3. Trả xác nhận có nội dung đã escape để model quan sát an toàn qua ảnh.
		// URL encoding can expand one byte to three characters (for example %E1).
		r.Body = http.MaxBytesReader(w, r.Body, 3*maxNoteBytes+1024)
		if err := r.ParseForm(); err != nil {
			http.Error(w, "invalid form", http.StatusBadRequest)
			return
		}
		text := strings.ReplaceAll(strings.ReplaceAll(r.PostForm.Get("text"), "\r\n", "\n"), "\r", "\n")
		if len(text) > maxNoteBytes {
			http.Error(w, "note is too large", http.StatusRequestEntityTooLarge)
			return
		}
		if err := os.WriteFile(filepath.Join(runDir, "note.txt"), []byte(text), 0o644); err != nil {
			http.Error(w, "could not save note", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = fmt.Fprintf(w, "<!doctype html><html><body><p>Saved</p><pre>%s</pre></body></html>", html.EscapeString(text))
	})
	return httptest.NewServer(mux)
}

func capture(ctx context.Context) ([]byte, error) {
	var screenshot []byte
	if err := chromedp.Run(ctx, chromedp.CaptureScreenshot(&screenshot)); err != nil {
		return nil, err
	}
	return screenshot, nil
}

func saveObservation(runDir string, step int, screenshot []byte, writeEvent func(map[string]any) error) error {
	// 1. Lưu ảnh theo số bước để có thể xem lại đúng trạng thái đã quan sát.
	// 2. Ghi tên ảnh vào log để liên kết trạng thái đó với quyết định của model.
	name := fmt.Sprintf("observation-%02d.png", step)
	if err := os.WriteFile(filepath.Join(runDir, name), screenshot, 0o644); err != nil {
		return err
	}
	return writeEvent(map[string]any{"event": "observation", "step": step, "screenshot": name, "bytes": len(screenshot)})
}

func mockDecision(step int, text string) action {
	// Chuỗi định trước: focus ô nhập → nhập nội dung → nhấn Save → báo done.
	// Mỗi lần gọi chỉ trả một hành động để kiểm tra cùng vòng chạy với model thật.
	switch step {
	case 1:
		return action{Type: "click", X: 200, Y: 220, Reason: "focus the note field"}
	case 2:
		return action{Type: "type", Text: text, Reason: "enter the requested text"}
	case 3:
		return action{Type: "click", X: 140, Y: 375, Reason: "save the note"}
	default:
		return action{Type: "done", Reason: "the note was saved"}
	}
}

func executeAction(ctx context.Context, a action) (string, error) {
	// 1. Chọn loại hành động và kiểm tra các giới hạn áp dụng để chặn thao tác ngoài contract.
	// 2. Chuyển quyết định thành sự kiện chuột, bàn phím hoặc chờ để tác động lên trình duyệt.
	// 3. Trả kết quả hoặc lỗi để vòng chạy ghi log và phản hồi cho model.
	switch a.Type {
	case "click":
		if a.X < 0 || a.X >= viewportWidth || a.Y < 0 || a.Y >= viewportHeight {
			return "", fmt.Errorf("click coordinate (%d,%d) is outside %dx%d viewport", a.X, a.Y, viewportWidth, viewportHeight)
		}
		if err := chromedp.Run(ctx, chromedp.MouseClickXY(float64(a.X), float64(a.Y))); err != nil {
			return "", err
		}
		return fmt.Sprintf("clicked (%d,%d)", a.X, a.Y), nil
	case "type":
		if err := chromedp.Run(ctx, input.InsertText(a.Text)); err != nil {
			return "", err
		}
		return fmt.Sprintf("typed %d characters", len(a.Text)), nil
	case "key":
		keyValue := ""
		switch a.Key {
		case "Enter", "Tab", "Backspace", "Escape":
			keyValue = map[string]string{
				"Enter": kb.Enter, "Tab": kb.Tab, "Backspace": kb.Backspace, "Escape": kb.Escape,
			}[a.Key]
		default:
			return "", fmt.Errorf("key %q is not allowed", a.Key)
		}
		if err := chromedp.Run(ctx, chromedp.KeyEvent(keyValue)); err != nil {
			return "", err
		}
		return "pressed " + a.Key, nil
	case "wait":
		if err := waitContext(ctx, 300*time.Millisecond); err != nil {
			return "", err
		}
		return "waited 300ms", nil
	case "done":
		return "done", nil
	default:
		return "", fmt.Errorf("action type %q is not allowed", a.Type)
	}
}

func modelDecision(ctx context.Context, client *http.Client, cfg config, task string, history []string, screenshot []byte) (modelResult, error) {
	// 1. Ghép yêu cầu, lịch sử và ảnh mới nhất để model biết mục tiêu cùng trạng thái hiện tại.
	// 2. Đóng gói contract JSON, giới hạn token và tùy chọn provider để kiểm soát request.
	// 3. Gửi HTTP có context và đọc phản hồi có giới hạn để lỗi hoặc hủy chạy được trả về.
	// 4. Giải mã nội dung và usage để vòng chạy xử lý quyết định, theo dõi chi phí.
	historyText := "(no prior actions)"
	if len(history) > 0 {
		historyText = strings.Join(history, "\n")
	}
	prompt := "Task: " + task + "\n\nPrior action/result history:\n" + historyText + `
Inspect only the latest screenshot and choose the next action that best advances the task. Return exactly one JSON object with these fields: type (required string), x and y (integer click coordinates), text (string for typing), key (one of Enter, Tab, Backspace, Escape), reason (brief string). Allowed type values: click, type, key, wait, done. Click coordinates must be inside the 900x600 screenshot. Use done only after the screenshot shows the task is complete. No prose or markdown outside the JSON object.`
	imageURL := "data:image/png;base64," + base64.StdEncoding.EncodeToString(screenshot)
	body := apiRequest{
		Model: cfg.model,
		Messages: []apiMessage{
			{Role: "system", Content: "You control a local browser from screenshot observations. Return a single JSON action matching the supplied contract."},
			{Role: "user", Content: []any{
				map[string]string{"type": "text", "text": prompt},
				map[string]any{"type": "image_url", "image_url": map[string]string{"url": imageURL, "detail": "high"}},
			}},
		},
		MaxTokens:      cfg.maxTokens,
		ResponseFormat: responseFormat{Type: "json_object"},
		Reasoning:      reasoningOptions{Enabled: false},
		Provider:       providerOptions{RequireParameters: true, Sort: "price"},
	}
	encoded, err := json.Marshal(body)
	if err != nil {
		return modelResult{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.endpoint, bytes.NewReader(encoded))
	if err != nil {
		return modelResult{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+cfg.apiKey)
	resp, err := client.Do(req)
	if err != nil {
		return modelResult{}, err
	}
	defer resp.Body.Close()
	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxAPIResponse))
	if err != nil {
		return modelResult{}, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return modelResult{}, fmt.Errorf("chat completions returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(respBytes)))
	}
	var decoded apiResponse
	if err := json.Unmarshal(respBytes, &decoded); err != nil {
		return modelResult{}, fmt.Errorf("decode chat completions response: %w", err)
	}
	if len(decoded.Choices) == 0 {
		return modelResult{}, errors.New("chat completions response has no choices")
	}
	decoded.Usage.Provider = decoded.Provider
	return modelResult{Content: decoded.Choices[0].Message.Content, Usage: decoded.Usage}, nil
}

func readAPIKey(dotenvPath string) (string, error) {
	// 1. Ưu tiên biến môi trường để có thể thay key mà không sửa file.
	// 2. Nếu chưa có key, đọc .env và tìm đúng biến cần dùng; không thực thi nội dung file.
	// 3. Bỏ dấu nháy bao ngoài và kiểm tra giá trị để trả key hoặc lỗi không lộ bí mật.
	if key := strings.TrimSpace(os.Getenv("OPENROUTER_API_KEY")); key != "" {
		return key, nil
	}
	file, err := os.Open(dotenvPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", errors.New("OPENROUTER_API_KEY is required; set it in the environment or add it to .env")
		}
		return "", fmt.Errorf("read .env: %w", err)
	}
	defer file.Close()
	contents, err := io.ReadAll(io.LimitReader(file, 1<<20))
	if err != nil {
		return "", fmt.Errorf("read .env: %w", err)
	}
	for _, line := range strings.Split(string(contents), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimSpace(strings.TrimPrefix(line, "export "))
		name, value, ok := strings.Cut(line, "=")
		if !ok || strings.TrimSpace(name) != "OPENROUTER_API_KEY" {
			continue
		}
		value = strings.TrimSpace(value)
		if strings.HasPrefix(value, "\"") || strings.HasPrefix(value, "'") {
			quote := value[0]
			if len(value) < 2 || value[len(value)-1] != quote {
				return "", errors.New("malformed OPENROUTER_API_KEY value in .env")
			}
			value = value[1 : len(value)-1]
		}
		if value == "" {
			break
		}
		return value, nil
	}
	return "", errors.New("OPENROUTER_API_KEY is required; set it in the environment or add it to .env")
}

func verifyNote(runDir, expected string) error {
	// 1. Đọc note.txt trên đĩa để kiểm tra kết quả thực tế của thao tác Save.
	// 2. So sánh từng byte với nội dung yêu cầu để phát hiện thiếu hoặc sai nội dung.
	actual, err := os.ReadFile(filepath.Join(runDir, "note.txt"))
	if err != nil {
		return fmt.Errorf("read saved note: %w", err)
	}
	if !bytes.Equal(actual, []byte(expected)) {
		return fmt.Errorf("saved note does not match expected bytes")
	}
	return nil
}

func waitContext(ctx context.Context, duration time.Duration) error {
	// 1. Tạo timer và hẹn giải phóng để chỉ chờ trong khoảng thời gian cần thiết.
	// 2. Chờ timer hoặc tín hiệu hủy để phản hồi ngay khi lượt chạy phải dừng.
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func strconvQuote(s string) string {
	quoted, _ := json.Marshal(s)
	return string(quoted)
}
