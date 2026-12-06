# Computer Use Harness Lab

Đây là dự án Go nhỏ để tìm hiểu cách nối một model với tác vụ trên trình duyệt. Tác vụ mẫu là nhập ghi chú vào trang cục bộ, lưu lại, rồi kiểm tra tệp đã lưu. Luồng harness được giữ rõ ràng: quan sát trình duyệt, chọn một hành động, thực hiện hành động đó và lặp lại đến khi kết thúc.

Đây là POC chỉ điều khiển trình duyệt. Chương trình mở một hồ sơ trình duyệt mới và thao tác trong cửa sổ đó; nó không điều khiển desktop hay sandbox toàn bộ hệ điều hành. Agent không có công cụ mở các trang bên ngoài tùy ý; trình duyệt được trỏ đến trang playground cục bộ.

Các nguyên tắc làm việc với AI agents được ghi trong [AGENTS.md](AGENTS.md).

## Quản lý các bản mẫu

- `main` chứa bản mẫu mới nhất đã hoàn thành và kiểm chứng ở phạm vi của nó.
- Annotated tag `poc-01`, `poc-02`, ... đánh dấu các bản mẫu hoàn chỉnh để xem và chạy lại. Giữ nguyên các tag đã tạo.
- Branch dùng cho công việc đang phát triển hoặc thử nghiệm, ví dụ `poc-02-desktop`. Khi hoàn thành, merge vào `main`, tạo tag mới và có thể xóa branch đã merge.
- Bản mẫu đầu tiên được đánh dấu `poc-01`: harness Go điều khiển trình duyệt qua ảnh màn hình, có mock và tích hợp OpenRouter.

Tag giữ các file đã commit, gồm code và README tương ứng. API key, bộ công cụ cục bộ và dữ liệu chạy trong `.env`, `.tools/`, `runs/` được bỏ qua; cần chuẩn bị lại theo hướng dẫn của từng bản mẫu khi chạy trên máy khác.

## Kiến trúc tổng thể đã triển khai

Các ô trong tiến trình Go là các nhóm trách nhiệm và hàm nằm trong cùng `main.go`. Trang ghi chú cục bộ là môi trường để harness thao tác; OpenRouter và provider phục vụ model nằm bên ngoài máy.

```mermaid
flowchart TB
    User["Người dùng<br/>CLI: nội dung ghi chú và cấu hình"]

    subgraph Local["Máy cục bộ"]
        Key[".env hoặc biến môi trường<br/>OPENROUTER_API_KEY"]

        subgraph GoProcess["Một tiến trình Go — main.go"]
            Harness["Harness — run()<br/>Vòng lặp, lịch sử, giới hạn và chi phí"]
            Mock["mockDecision()<br/>Quyết định định trước"]
            ModelClient["modelDecision()<br/>Đóng gói ngữ cảnh và gọi HTTP"]
            Computer["capture() / executeAction()<br/>chromedp + Chrome DevTools Protocol"]
            Web["newPlaygroundServer()<br/>HTTP server loopback: GET / và POST /save"]
            Verify["verifyNote()<br/>Đối chiếu file với nội dung yêu cầu"]
        end

        Browser["Chrome / Chromium<br/>Trang ghi chú, viewport 900 × 600"]
        HTML["playground.html<br/>Giao diện và form HTML"]

        subgraph Artifacts["runs/ — thư mục riêng cho từng lượt"]
            Events["events.jsonl<br/>Quan sát, quyết định, kết quả, usage, lý do dừng"]
            Images["observation-*.png<br/>Ảnh màn hình qua từng bước"]
            Note["note.txt<br/>Kết quả do ứng dụng ghi khi Save"]
        end
    end

    subgraph Remote["Dịch vụ bên ngoài"]
        Router["OpenRouter<br/>Chat Completions API"]
        Model["Provider phục vụ model<br/>Mặc định: DeepSeek V4.1 Flash 1017"]
    end

    User -->|Tham số CLI| Harness
    Key -->|parseConfig / readAPIKey| Harness
    Harness -->|Chế độ mock| Mock
    Mock -->|Một hành động| Harness
    Harness -->|Chế độ openrouter| ModelClient
    ModelClient -->|HTTPS: yêu cầu + lịch sử + ảnh mới nhất| Router
    Router -->|Request inference| Model
    Model -->|Phản hồi model| Router
    Router -->|JSON hành động + usage| ModelClient
    ModelClient -->|Nội dung quyết định + token và chi phí| Harness

    Harness -->|Yêu cầu chụp ảnh hoặc thực thi| Computer
    Computer -->|PNG, kết quả hoặc lỗi| Harness
    Computer <-->|CDP: ảnh và sự kiện chuột, bàn phím| Browser
    HTML -->|go:embed| Web
    Browser -->|HTTP: tải trang hoặc gửi form Save| Web
    Web -->|HTML và trang xác nhận| Browser
    Web -->|Ghi file khi nhận POST /save| Note

    Harness -->|Ghi sự kiện| Events
    Harness -->|Lưu ảnh quan sát| Images
    Harness -->|Kiểm chứng khi kết thúc| Verify
    Note -->|Đọc nội dung trên đĩa| Verify
    Verify -->|Khớp, sai hoặc thiếu file| Harness
    Harness -->|PASS / FAIL và chi phí báo cáo| User
```

Cách đọc sơ đồ:

1. **Đầu vào:** CLI cung cấp nội dung ghi chú và các giới hạn. `parseConfig()` đọc cấu hình; `readAPIKey()` lấy key từ môi trường hoặc `.env` khi chạy OpenRouter.
2. **Vòng tương tác:** `run()` lấy ảnh từ trình duyệt, chọn nguồn quyết định theo chế độ, rồi gọi `executeAction()`. Kết quả hoặc lỗi được thêm vào lịch sử; ảnh sau hành động trở thành observation cho vòng tiếp theo.
3. **Nhánh AI:** `modelDecision()` gửi yêu cầu, toàn bộ lịch sử hành động/kết quả và ảnh mới nhất qua OpenRouter. Model trả quyết định; harness kiểm tra và thực thi quyết định đó. Chế độ mock lấy hành động từ `mockDecision()` ngay trong tiến trình Go.
4. **Môi trường thử nghiệm:** trình duyệt tải `playground.html` từ server Go. Khi nhấn Save, trình duyệt gửi form tới `/save`; server ghi `note.txt` và trả trang xác nhận để model quan sát.
5. **Bằng chứng và kết thúc:** harness lưu log, ảnh, usage và lý do dừng. `verifyNote()` đọc file thực tế; lượt chạy chỉ thành công khi model báo `done` và file khớp yêu cầu trong các giới hạn đã đặt.

Lịch sử tác vụ được giữ trong bộ nhớ của `run()` trong suốt một lượt chạy. Ảnh, log và file kết quả được lưu trên đĩa để xem lại; hiện chưa có cơ chế nạp lịch sử từ lượt trước để tiếp tục nhiệm vụ.

## Yêu cầu

- Go 1.26 trở lên.
- Có Chrome hoặc Chromium trên máy. Chương trình tự tìm trên PATH, các vị trí cài phổ biến của macOS và cache Chromium của Playwright; có thể ghi đè bằng `-chrome`.
- Để chạy với model, cần có `OPENROUTER_API_KEY` trong môi trường hoặc trong file `.env` tại thư mục dự án, cùng quyền dùng model qua OpenRouter.

Go SDK dùng chung cho các dự án. Trên macOS có Homebrew, cài một lần rồi kiểm tra:

```sh
brew install go
go version
```

Các dependency riêng của dự án được khai báo trong `go.mod` và `go.sum`. Dùng module cache và build cache mặc định của Go; không cần đặt `GOPATH` hay `GOCACHE` riêng. Máy hiện tại đã có Go qua Homebrew tại `/opt/homebrew/bin/go`, dùng được trong terminal mới.

Nếu terminal cũ còn giữ các thiết lập `.tools/` từ hướng dẫn trước, mở terminal mới để dùng Go chung. Bộ SDK và cache cũ trong `.tools/` không còn cần cho việc chạy dự án.

## Các lệnh thường dùng

Chạy các lệnh sau tại thư mục dự án. Không cần gán biến `CHROME` hay truyền đường dẫn mỗi lần chạy.

| Lệnh | Mục đích |
| --- | --- |
| `make` hoặc `make help` | Xem các lệnh có sẵn. |
| `make run-mock` | Chạy harness với quyết định mock, không gọi model. |
| `make run-ai` | Chạy AI thật qua OpenRouter, đọc key từ `.env`. |
| `make test` | Chạy test không cần trình duyệt. |
| `make test-browser` | Chạy test trình duyệt với API giả lập, không tốn tiền model. |
| `make check` | Kiểm tra code bằng `go vet`. |
| `make fmt` | Định dạng code Go. |

Makefile chỉ gom các lệnh Go; các cờ bổ sung được truyền qua `ARGS`.

## Chạy mock

Bắt đầu bằng mock có kết quả định trước. Mock dùng cùng vòng observe, decide, execute với chế độ model, nhưng trả về chuỗi bốn hành động đã biết:

```sh
make run-mock
```

Mock nhấn vào vùng ghi chú, nhập nội dung mặc định `Hello World`, nhấn Save rồi kết thúc. Ứng dụng phục vụ trang playground cục bộ và ghi mỗi lần chạy vào thư mục riêng dưới `runs/`:

```text
runs/<timestamp-random>/
  events.jsonl
  observation-01.png
  observation-02.png
  ...
  note.txt
```

`events.jsonl` ghi lại yêu cầu, ảnh quan sát, quyết định, kết quả thực hiện và lý do kết thúc. Các file `observation-*.png` lưu ảnh trình duyệt trong quá trình chạy; mỗi quyết định tham chiếu ảnh mà model đã nhận. Trang web gửi form để server lưu `note.txt`; đây là kết quả cần kiểm tra. Tên thư mục riêng giúp các lần chạy không ghi đè lên nhau.

## Chạy với model qua OpenRouter

Chế độ `openrouter` tự đọc `OPENROUTER_API_KEY` từ môi trường trước, rồi mới tìm trong `.env` ở thư mục dự án. Không cần xuất key ra terminal nếu đã lưu trong `.env`. File này dùng cú pháp đơn giản `KEY=value`; có thể có dấu nháy quanh giá trị hoặc `export` trước tên key, dòng chú thích bắt đầu bằng `#` được bỏ qua. Giá trị không hỗ trợ nội suy biến shell. Không đưa key vào Git hoặc log.

```sh
make run-ai
```

Có thể đổi model, endpoint, hoặc giới hạn số token sinh ra:

```sh
make run-ai ARGS='-model deepseek/deepseek-v4.1-flash-1017 -max-tokens 256'
```

Yêu cầu ban đầu là lưu `Hello World`. Dùng `-text` để yêu cầu một nội dung khác:

```sh
make run-ai ARGS='-text "Ghi chú do model nhập"'
```

Prompt và phản hồi dùng JSON mode của Chat Completions; request yêu cầu OpenRouter chọn provider hỗ trợ đủ các tham số (`require_parameters: true`) và sắp xếp tuyến theo giá. Nếu không có tuyến đáp ứng yêu cầu, request có thể thất bại thay vì âm thầm bỏ tham số. Reasoning token được tắt và giới hạn token đầu ra mặc định là 256. Mỗi quyết định mô tả một hành động, ví dụ:

```json
{"type":"click","x":180,"y":230}
```

Các hành động được hỗ trợ: `click`, `type`, `key`, `wait` và `done`. Tên phím gồm `Enter`, `Tab`, `Backspace`, `Escape`. Trong chế độ model, model chọn hành động dựa trên ảnh chụp trình duyệt và yêu cầu; không dùng sẵn tọa độ click của mock. Hãy kiểm tra log và nội dung thật trong `note.txt` để xác định tác vụ đã hoàn thành hay chưa.

### Chọn model và theo dõi chi phí

Model mặc định là [`deepseek/deepseek-v4.1-flash-1017`](https://openrouter.ai/deepseek/deepseek-v4.1-flash-1017). Model này có đầu vào ảnh và đã hoàn thành tác vụ ghi chú trong lượt thử thực tế bên dưới. Có thể cân nhắc các model dưới đây khi so sánh khả năng đọc ảnh, tuân thủ JSON và chi phí. Bảng ghi giá USD trên một triệu token input/output được xem ngày 6/12/2026; đây là giá hiển thị trong catalog, không phải báo giá hay cam kết số tiền bị tính. Giá, provider và tuyến phục vụ có thể khác nhau.

| Model OpenRouter | Giá catalog input/output (USD/1M token) |
| --- | --- |
| [`qwen/qwen4-35b-a3b`](https://openrouter.ai/qwen/qwen4-35b-a3b) | $0.06 / $0.36 (catalog có tuyến thấp từ $0.04 / $0.30) |
| [`deepseek/deepseek-v4.1-flash-1017`](https://openrouter.ai/deepseek/deepseek-v4.1-flash-1017) | từ $0.02 / $0.20; tuyến khác có thể cao hơn đáng kể |
| [`anthropic/claude-haiku-5.5`](https://openrouter.ai/anthropic/claude-haiku-5.5) | $0.10 / $0.50 |
| [`openai/gpt-6-luna`](https://openrouter.ai/openai/gpt-6-luna) | $0.10 / $0.50 |
| [`nvidia/nemotron-3.5-super-vl`](https://openrouter.ai/nvidia/nemotron-3.5-super-vl) | $0.15 / $0.47 (có tuyến thấp từ $0.06 / $0.35) |
| [`google/gemini-3.5-flash-lite`](https://openrouter.ai/google/gemini-3.5-flash-lite) | $0.30 / $2.50 |

Log sự kiện `model_usage` ghi số token input/output (`prompt_tokens`, `completion_tokens`), tên provider và `cost` nếu OpenRouter trả chi phí. Phần tổng kết lượt chạy cộng các chi phí được báo cáo và có cờ `cost_complete` cho biết dữ liệu có đầy đủ hay không. Nếu provider không trả chi phí cho một request, log sẽ không có số đó; không nên hiểu thiếu số liệu là request miễn phí. Dùng `events.jsonl` và trang [giá OpenRouter](https://openrouter.ai/models) để đối chiếu theo model và provider thực tế.

## Tham số

| Tham số | Mặc định | Ý nghĩa |
| --- | --- | --- |
| `-mode` | `mock` | Chọn `mock` hoặc `openrouter`. |
| `-chrome` | tự tìm | Đường dẫn Chrome hoặc Chromium executable. |
| `-headless` | `true` | Chạy ẩn trình duyệt; đặt `false` để quan sát cửa sổ. |
| `-text` | `Hello World` | Nội dung tác vụ yêu cầu agent lưu. |
| `-max-steps` | `12` | Số vòng observe/decide/execute tối đa. |
| `-timeout` | `2m` | Thời gian tối đa cho tác vụ. |
| `-model` | `deepseek/deepseek-v4.1-flash-1017` | Tên model OpenRouter. |
| `-endpoint` | `https://openrouter.ai/api/v1/chat/completions` | URL Chat Completions API. |
| `-max-tokens` | `256` | Số token phản hồi tối đa; phải lớn hơn 0. |

Để xem trình duyệt khi chạy:

```sh
make run-mock ARGS='-headless=false'
```

Khi muốn chọn một bản Chrome cụ thể, truyền đường dẫn để ghi đè kết quả tự tìm:

```sh
make run-ai ARGS='-chrome "/path/to/chrome"'
```

Các lệnh Go trực tiếp cũng dùng cùng cơ chế tự tìm; nếu không cần Makefile, có thể chạy:

```sh
go run .
go run . -mode openrouter
```

Nếu không tìm thấy trình duyệt, chương trình báo cách cài hoặc truyền `-chrome`. Khi mở được trình duyệt, log ghi sự kiện `browser` với executable đã chọn để có thể kiểm tra.

Thử giảm `-max-steps` để quan sát giới hạn vòng lặp. Nếu số bước không đủ, lượt chạy phải kết thúc với lý do chạm giới hạn thay vì chạy mãi.

## Vòng lặp harness

```text
yêu cầu + trang cục bộ
       |
       v
chụp ảnh trình duyệt để quan sát
       |
       v
mock hoặc model chọn một hành động
       |
       v
kiểm tra và thực hiện hành động được hỗ trợ
       |
       +----> ghi kết quả, chụp ảnh mới, lặp lại
       |
       v
done, timeout, lỗi hoặc hết số bước
```

Harness gửi ảnh chụp mới nhất cùng toàn bộ lịch sử hành động và kết quả dưới dạng văn bản để model dùng ở quyết định tiếp theo. Không gửi trạng thái DOM của trình duyệt. Đây là ngữ cảnh ngắn hạn cho tác vụ hiện tại, không phải long-term memory. Mock hữu ích để kiểm tra harness có thực hiện và ghi nhận quyết định không; nó không kiểm tra khả năng hiểu ảnh hay suy luận của model.

Sau khi chạy, tự kiểm tra kết quả: mở thư mục lượt chạy tương ứng và so sánh `note.txt` với nội dung đã yêu cầu. Câu trả lời “đã xong” của model không chứng minh thao tác lưu thành công.

Harness chỉ báo `PASS` khi nhận `done` và nội dung file khớp với yêu cầu. Hết số bước, timeout hay lỗi vẫn là thất bại, kể cả khi file đã được lưu. Ký tự xuống dòng được chuẩn hóa về LF vì form HTML gửi CRLF.

## Kiểm chứng

Kiểm tra phần lưu file, đối chiếu nội dung và contract HTTP với API giả lập:

```sh
make test
make check
```

Chạy thêm kiểm tra tích hợp trên trình duyệt thật, tự tìm Chrome như khi chạy harness:

```sh
make test-browser
```

Có thể ghi đè trình duyệt dùng cho test bằng `CUA_TEST_CHROME="/path/to/chrome" make test-browser`.

Các trường hợp gồm lưu ghi chú tiếng Việt nhiều dòng; API giả lập trả JSON sai rồi tọa độ sai, sau đó hoàn thành bằng Tab/Enter; model nói `done` trước khi lưu; và hết số bước sau khi đã lưu. Test dùng thư mục tạm. API giả lập kiểm tra đường đi của dữ liệu; chưa chứng minh năng lực của model thật. Kết quả model thật cần được đánh giá qua lần chạy OpenRouter và nội dung tệp đã lưu.

Đã chạy qua `go test ./...`, `go vet ./...` và cả bốn trường hợp tích hợp trên Chromium. Lượt demo mock để xem lại có tại `runs/20261206T131333.689138000Z-2206257179/`: bốn quyết định, bốn ảnh quan sát, file `note.txt` chứa `Hello World`, kết thúc `model_done` và `success: true` trong log.

Đã thử model thật qua OpenRouter ngày 6/12/2026, cùng tác vụ `Hello World`, giới hạn 6 bước và 256 token mỗi quyết định:

| Model | Provider thực tế | Số request | Kết quả | Chi phí API báo cáo (USD) | Thư mục trong `runs/` |
| --- | --- | --- | --- | --- | --- |
| Qwen4 35B A3B | Venice | 5 | Fail: sai tọa độ, lưu ghi chú rỗng rồi báo done; harness phát hiện nội dung không khớp | $0.00022928 | `20261206T132314.433639000Z-844907479` |
| DeepSeek V4.1 Flash 1017 | Wafer | 4 | Pass: file chứa đúng nội dung yêu cầu | $0.000145744 | `20261206T132406.550544000Z-49534792` |

Tổng hai lượt thử là $0.000375024 theo `usage.cost` trả về; cả hai log có `cost_complete: true`. Chọn DeepSeek làm mặc định dựa trên kết quả này và giá thấp. Mỗi model mới thử một lượt trên một tác vụ ngắn; chưa đủ để kết luận model nào tốt hơn nói chung. Không tự động đổi sang model khác hay retry request khi API lỗi.

## Nơi bắt đầu tìm hiểu

- `playground.html` định nghĩa trang ghi chú cục bộ và form POST thông thường.
- Đọc `run()` trong `main.go` để theo dõi toàn bộ vòng chạy; nhánh `mock`/`openrouter` chỉ khác cách lấy quyết định.
- `capture()` chụp ảnh; `mockDecision()` trả quyết định định trước; `modelDecision()` đóng gói ảnh, lịch sử và gọi HTTP; `executeAction()` biến JSON thành thao tác.
- `verifyNote()` kiểm tra kết quả độc lập. `newPlaygroundServer()` là môi trường ghi chú thử nghiệm, không phải công cụ cho model đọc file.
- Thử sửa prompt trong `modelDecision()`, tọa độ mock trong `mockDecision()`, hoặc vị trí phần tử trong `playground.html`, rồi so sánh các lượt chạy.
- Log và ảnh chụp giúp đối chiếu điều model nhìn thấy với thao tác trình duyệt thực hiện.

Trang dùng form HTML gốc, không cần JavaScript để nhập hoặc lưu ghi chú. Server Go xử lý `/save` và hiển thị trang xác nhận đã lưu. Giao diện được giữ nhỏ để tập trung thử nghiệm harness thay vì hành vi ứng dụng.

## Lý do chọn cách làm này

- **Một tác vụ ngắn, trang cục bộ:** dễ kiểm tra kết quả sau khi chạy và có môi trường cụ thể cho trình duyệt quan sát.
- **Mock và model dùng chung vòng lặp:** mock kiểm tra cơ chế harness độc lập với năng lực model; model thật ra quyết định từ ảnh quan sát thực tế.
- **Ít loại hành động:** một số thao tác trình duyệt cơ bản đủ để tìm hiểu contract mà chưa cần framework tự động hóa tổng quát.
- **Có log và ảnh chụp:** có thể xem lại từng quyết định và bối cảnh trực quan sau mỗi lần chạy.
- **Không dùng agent framework:** điều khiển trình duyệt và gửi HTTP request đến model trực tiếp giúp luồng xử lý gần với code để dễ học.

Tài liệu tham khảo: dự án [chromedp](https://github.com/chromedp/chromedp), [OpenRouter Chat Completions API](https://openrouter.ai/docs/api-reference/chat-completion) và [catalog model cùng giá](https://openrouter.ai/models).
