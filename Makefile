.DEFAULT_GOAL := help

# Các cờ Go CLI bổ sung, ví dụ: make run-ai ARGS='-headless=false'.
ARGS ?=

.PHONY: help run-mock run-ai test test-browser check fmt

help:
	@printf '%s\n' \
	  'make run-mock      Chạy harness với mock, không gọi model' \
	  'make run-ai        Chạy AI qua OpenRouter, đọc key từ .env' \
	  'make test          Chạy các test không cần trình duyệt' \
	  'make test-browser  Chạy test trình duyệt với API giả lập' \
	  'make check         Kiểm tra code bằng go vet' \
	  'make fmt           Định dạng code Go' \
	  'Thêm cờ CLI bằng ARGS, ví dụ: make run-ai ARGS="-headless=false"'

run-mock:
	go run . -mode mock $(ARGS)

run-ai:
	go run . -mode openrouter $(ARGS)

test:
	go test ./...

test-browser:
	CUA_TEST_BROWSER=1 go test -run TestBrowserHarness -v .

check:
	go vet ./...

fmt:
	go fmt ./...
