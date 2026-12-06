# Computer Use Harness — Mục tiêu và định hướng POC

## 1. Bối cảnh và mục tiêu cốt lõi

Tôi muốn hiểu bản chất của việc kết nối một AI model với môi trường máy tính để model có thể tự quan sát, ra quyết định và thực hiện nhiệm vụ do người dùng giao.

Mục tiêu dài hạn không chỉ là có một Computer Use Agent hoạt động được, mà là có đủ hiểu biết và kinh nghiệm để tự thiết kế, xây dựng và tối ưu harness theo nhu cầu riêng.

Trọng tâm nghiên cứu là **harness bao quanh AI model**, không phải huấn luyện model.

## 2. Chiến lược tiếp cận

- **First principles thinking:** xuất phát từ vấn đề cần giải quyết, hiểu cơ chế nền tảng và lý do của các quyết định thiết kế trước khi lựa chọn giải pháp.
- **Learning by doing:** tự xây dựng các bản mẫu, quan sát hành vi thực tế, nhận diện hạn chế và cải tiến dựa trên kết quả thực nghiệm.
- **Tham khảo open-source:** học từ mã nguồn, cơ chế và kinh nghiệm của các hệ thống hiện có; không lấy một Computer Use framework hoàn chỉnh làm nền móng rồi chỉ sửa đổi bề mặt. Có thể sử dụng các thư viện và API cấp thấp phù hợp.
- **Feedback loop ngắn:** ưu tiên sớm có bản mẫu chạy được thay vì cố gắng hoàn thiện kiến trúc ngay từ đầu. Chỉ bổ sung độ phức tạp khi có vấn đề thực tế cần giải quyết.
- **Phân rã theo mục tiêu:** xác định các mục tiêu ngắn hạn và xử lý từng vấn đề nhỏ để đạt mục tiêu lớn hơn. Có thể thay đổi, hợp nhất hoặc loại bỏ các mục tiêu khi có thêm hiểu biết; không cần quy trình quản lý dự án phức tạp.

## 3. Mô hình hệ thống

Toàn bộ Computer Use System có thể phân rã thành bốn thành phần theo trách nhiệm:

```mermaid
flowchart LR
    subgraph H[Harness]
        O[Thu thập quan sát] --> D[Vận hành AI ra quyết định]
        D --> A[Thực thi quyết định của AI]
    end
    A --> E[Môi trường máy tính]
    E --> O
```

Harness chịu trách nhiệm vận hành ba thành phần tương tác với môi trường máy tính. AI model cung cấp năng lực ra quyết định; harness tổ chức việc sử dụng năng lực đó và kết nối quyết định với hành động thực tế.

Đây là sự phân chia trách nhiệm, không phải yêu cầu phải triển khai thành ba module hoặc service độc lập.

Để hệ thống vận hành ở mức cơ bản, cần giải quyết năm vấn đề thiết kế:

| Vấn đề | Điều cần xác định |
|---|---|
| Quan sát môi trường | Thu thập thông tin gì, bằng cách nào và khi nào? |
| Điều khiển máy tính | Có thể thực hiện những hành động nào và bằng cơ chế nào? |
| Contract | Model, harness và môi trường trao đổi quan sát, quyết định, hành động và kết quả theo quy ước nào? |
| Quá trình vận hành | Tổ chức quá trình quan sát, ra quyết định, thực thi, nhận phản hồi và kết thúc như thế nào? |
| Duy trì thông tin | Cần giữ và cung cấp lại những thông tin gì xuyên suốt nhiệm vụ? |

## 4. Mục tiêu và phạm vi POC đầu tiên

**Xây dựng một harness tối thiểu có khả năng giúp AI model tự hoàn thành các nhiệm vụ đơn giản trên máy tính thông qua một chuỗi tương tác liên tục.**

- Nhiệm vụ có mục tiêu rõ ràng, kết quả có thể kiểm chứng và chuỗi hành động ngắn (khoảng 10–20 bước hoặc ít hơn).
- Model tự quyết định hành động dựa trên quan sát thực tế, không sử dụng kịch bản hành động lập trình sẵn dành riêng cho nhiệm vụ khi chạy với model thật.
- Harness thực thi quyết định, thu thập phản hồi, tiếp tục vòng tương tác và kết thúc có kiểm soát, không cần người dùng can thiệp giữa chừng.
- Ưu tiên một môi trường máy tính và một model cho mỗi bản mẫu để giảm độ phức tạp.

Chưa cần tối ưu latency, chi phí inference, chất lượng chuỗi hành động, khả năng thực hiện nhiệm vụ phức tạp, long-term memory hay multi-agent orchestration. Chỉ cần cơ chế thực thi và giới hạn an toàn tối thiểu trong môi trường thử nghiệm.

## 5. Đánh giá POC

Đánh giá dựa trên hai mục tiêu, sử dụng kết quả **Pass/Fail**. Chưa cần hệ thống benchmark hoặc evaluator tự động.

| Mục tiêu | Phương pháp | Tiêu chí thành công |
|---|---|---|
| Tính đúng đắn về kỹ thuật | Dùng mock model cung cấp quyết định biết trước. | Harness thực hiện đúng luồng, thực thi đúng quyết định, thu thập phản hồi và kết thúc theo thiết kế. Có logs để kiểm chứng. |
| Tính đúng đắn về nghiệp vụ sản phẩm | Dùng AI model thật tự ra quyết định. | Nhiệm vụ người dùng giao được hoàn thành, xác nhận từ kết quả thực tế chứ không chỉ từ lời báo cáo của model. |

Mock model và model thật nên sử dụng cùng cơ chế vận hành của harness. Mock model giúp kiểm chứng implementation độc lập với năng lực ra quyết định của AI, trong phạm vi các trường hợp đã thử.

Dữ liệu tối thiểu cần lưu:

- Yêu cầu của người dùng.
- Observation, quyết định của model, kết quả thực thi hoặc lỗi, và observation tiếp theo ở mỗi vòng tương tác. Observation tiếp theo có thể dùng lại cho vòng sau.
- Lý do kết thúc và thông tin đủ để kiểm tra kết quả cuối cùng.

Có thể kiểm tra logs và trạng thái cuối của môi trường bằng tay. Ví dụ: yêu cầu tạo file `hello.txt` với nội dung `Hello World` được đánh giá bằng việc kiểm tra file thực tế và nội dung của nó. Đây là ví dụ nhiệm vụ, không phải test case bắt buộc.

## 6. Phân nhóm mục tiêu cần xử lý

| Nhóm | Các mục tiêu nhỏ |
|---|---|
| Tương tác với máy tính | Xác định môi trường thử nghiệm; có khả năng quan sát môi trường; có khả năng điều khiển môi trường. |
| Vận hành AI | Thiết lập contract; vận hành quá trình ra quyết định và thực thi liên tục; duy trì thông tin xuyên suốt nhiệm vụ. |
| Kiểm chứng hệ thống | Ghi nhận quá trình vận hành; kiểm chứng bằng mock model; kiểm chứng bằng model thật. |

Đây là bản phân rã ban đầu, không phải checklist cố định hay thứ tự triển khai bắt buộc. Mỗi mục tiêu được xử lý bằng những hoạt động cần thiết như nghiên cứu, phân tích, lựa chọn giải pháp, triển khai và kiểm thử. Có thể kiểm chứng từng phần ngay khi triển khai.

## 7. Định hướng xây dựng các bản mẫu

Ở thời điểm hiện tại, ưu tiên tạo ra một vài bản mẫu chạy được để tích lũy kinh nghiệm thực tế, hiểu rõ hơn cơ chế Computer Use và khám phá các lựa chọn thiết kế. Không xem bản mẫu đầu tiên là kiến trúc cuối cùng.

Một điểm khởi đầu khả thi là thực hiện một vòng **quan sát → hành động → quan sát kết quả** mà chưa cần AI model, sau đó kết nối mock model và model thật. Đây là hướng thực nghiệm đề xuất, không phải trình tự bắt buộc.

Hệ điều hành, AI model, ngôn ngữ lập trình, thư viện, cơ chế quan sát và điều khiển cụ thể, cấu trúc codebase, nhiệm vụ thử nghiệm và giới hạn số bước chính xác chưa được chốt. Các quyết định này sẽ được lựa chọn dựa trên mục tiêu của từng bản mẫu, với lý do rõ ràng và ưu tiên sự đơn giản.
