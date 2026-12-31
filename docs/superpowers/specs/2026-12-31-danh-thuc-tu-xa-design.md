# Đánh thức máy từ xa: thiết kế

## Mục đích

Máy được điều khiển cứ ngủ, và dậy khi người điều khiển gọi qua Internet, dùng được cho mọi máy có VView trên Windows và Linux. Việc đầu tiên cần tới: máy Dell chạy GitHub Actions runner.

## Các lần duyệt

| Lần | Nội dung | Kết quả |
|---|---|---|
| 1/3 | Kế hoạch dùng điện thoại Android luôn bật để gọi máy dậy | Duyệt ngày 2026-12-31: "Duyệt, code luôn" |
| 2/3 | Xem bản chạy thử | Chờ |
| 3/3 | Cập nhật máy chủ, gộp vào `main`, phát hành | Chờ |

Ý riêng của chủ dự án: máy chỉ dậy khi được gọi. Cách cho máy tự dậy theo giờ đã bị bỏ, không đề xuất lại.

## Các cách đã xem xét

| Cách | Vì sao chọn hoặc bỏ |
|---|---|
| Điện thoại Android rẻ ở cùng mạng (**chọn**) | Dùng được sau modem 4G và sau NAT, không phải chỉnh modem |
| Máy tự dậy theo giờ để xem có ai gọi | Bị bỏ: máy phải dậy khi không ai cần |
| Gửi thẳng gói Wake-on-LAN qua Internet, mở cổng ở modem | Modem 4G thường không có IP công cộng, modem ở nhà không có chức năng này |

## Cách chạy

1. Bật chức năng: máy tạo khóa 32 byte, bật Wake-on-LAN trên card mạng (NetworkManager trên Linux, PowerShell với quyền quản trị trên Windows), hiện mã QR `vview-wake://add?v=1&s=…&k=…&m=…&n=…`.
2. Điện thoại nối WebSocket tới máy chủ và gửi `watch` với các **topic**. Topic là 16 byte đầu của HMAC-SHA256(khóa, `vview-wake-topic-v1`).
3. Trong mỗi phiên đã xác thực, máy bị điều khiển gửi khóa cho máy điều khiển (`wake` trên kênh ctl). Khóa được lưu nếu chọn **Nhớ mật khẩu**. Khóa rỗng nghĩa là đã tắt.
4. Bấm **Đánh thức**: máy điều khiển gửi `wake` với topic và lệnh `giờ ‖ ngẫu nhiên ‖ HMAC`. Máy chủ trả `ringing` hoặc lỗi `nophone`, và chuyển lệnh tới điện thoại.
5. Điện thoại kiểm tra lệnh, gửi gói Wake-on-LAN 6 lần trong 10 giây, trả `woke`. Máy điều khiển thử nối lại trong 3 phút.
6. Máy vừa dậy tự nối lại máy chủ ngay và giữ mình thức: 10 phút sau khi dậy, 30 phút sau khi có người điều khiển, và suốt lúc `Runner.Worker` chạy.

Máy đang ngủ có thể vẫn được máy chủ coi là trực tuyến một lúc. Vì vậy nút **Đánh thức** cũng hiện sau 4 giây kết nối mà máy kia không trả lời.

## Chỗ trong mã

- `internal/wake`: khóa, lệnh gọi, bật Wake-on-LAN. `android/…/Machine.java` làm đúng như vậy; hai bên thử với cùng một bộ số.
- `cloudflare/src/hub.ts` và `internal/server`: `watch`, `wake`, `woke`.
- `internal/core/wake.go`: gọi điện thoại, giữ máy thức, mã QR. `internal/power/awake_*.go`: nói với hệ điều hành.
