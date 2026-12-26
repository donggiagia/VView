# Tiến độ VView

Cập nhật cuối mỗi buổi làm việc. Không ghi mật khẩu, khóa hay dữ liệu thật của khách vào tệp này.

Cập nhật lần cuối: 2026-12-26

## Đã làm

- **Giai đoạn 1, bản Windows:** xem và điều khiển màn hình bằng ID và mật khẩu, mật khẩu mặc định, tự chạy cùng Windows, tự mở lại sau khi lỗi với ID và mật khẩu cũ, menu Giới thiệu.
- **Máy chủ trung gian bản Cloudflare** (thư mục `cloudflare`): viết xong, 17 phép thử đạt, app thật đã chạy với máy chủ này trên máy phát triển.
- **Kết nối nhanh hơn:** app không còn chờ những card mạng không ra được Internet. Lần thử với máy chủ mới giảm từ 8,4 giây còn 1–2 giây.
- **Địa chỉ máy chủ:** nhập tên miền trần thì app tự dùng kết nối mã hóa.
- **Tài khoản Cloudflare:** đã đăng nhập `cf` trên máy phát triển và tạo khóa TURN tên `vview`. Khóa chỉ nằm trong `cloudflare/.env.secrets` trên máy đó, không có trong repo.

## Đang kẹt

- **Máy chủ chưa lên Cloudflare vì chưa chọn địa chỉ.** Tài khoản chưa đăng ký tên miền con `workers.dev`, nên lệnh `cf deploy` bị từ chối. Có hai cách:
  - dùng `vview.donggiagia.com` (đề xuất): cần kiểm tra bản ghi CAA của tên miền trước;
  - đăng ký tên miền con `workers.dev` trên trang Cloudflare.

## Chưa thử được

- Hai máy thật ở hai mạng khác nhau.
- Chuyển tiếp hình qua TURN của Cloudflare (mới thử với dữ liệu giả lập).
- Tự chạy sau khi khởi động lại Windows thật.
- Tốc độ hình: đạt khoảng 14 hình/giây khi cả hai đầu chạy trên cùng một máy, mục tiêu là 15. Cần đo lại trên hai máy.

## Bước tiếp theo

1. Chốt địa chỉ máy chủ, đưa lên Cloudflare, thử app qua Internet.
2. Đóng gói lại app với địa chỉ đó làm mặc định: `.\build.ps1 -Server <địa chỉ>`.
3. Thử trên hai máy ở hai mạng khác nhau.
4. Các phần chưa làm: gửi file, chat, âm thanh, điều khiển màn hình đăng nhập và hộp thoại UAC, bản Linux X11. Chi tiết trong [bản thiết kế](docs/superpowers/specs/2026-12-26-vview-design.md).
