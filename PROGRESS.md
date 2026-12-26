# Tiến độ VView

Cập nhật cuối mỗi buổi làm việc. Không ghi mật khẩu, khóa hay dữ liệu thật của khách vào tệp này.

Cập nhật lần cuối: 2026-12-27

## Đã làm

- **Giai đoạn 1, bản Windows:** xem và điều khiển màn hình bằng ID và mật khẩu, mật khẩu mặc định, tự chạy cùng Windows, tự mở lại sau khi lỗi với ID và mật khẩu cũ, menu Giới thiệu.
- **Máy chủ trung gian bản Cloudflare** (thư mục `cloudflare`): viết xong, 17 phép thử đạt, app thật đã chạy với máy chủ này trên máy phát triển.
- **Kết nối nhanh hơn:** app không còn chờ những card mạng không ra được Internet. Lần thử với máy chủ mới giảm từ 8,4 giây còn 1–2 giây.
- **Địa chỉ máy chủ:** nhập tên miền trần thì app tự dùng kết nối mã hóa.
- **Máy chủ đã chạy trên Internet** tại `vview.donggiagia.com`. App bản phát hành tự dùng địa chỉ này. Đã thử với máy chủ thật: cấp ID, điều khiển, và truyền hình qua TURN của Cloudflare.
- **Khóa TURN** chỉ nằm trong `cloudflare/.env.secrets` trên máy phát triển, không có trong repo.
- **Sửa hai lỗi chỉ thấy khi chạy với máy chủ thật:**
  - người xem thoát ra mà máy bị điều khiển vẫn báo bận 14–18 giây, giờ còn 0,2 giây;
  - kết nối mất 5–8,5 giây, giờ còn 3,5–5,3 giây.

- **Đã điều khiển được giữa hai máy thật** (bản 0.1.0).
- **Bản 0.2.0:**
  - chat hai chiều, F1 mở nhanh, máy bị điều khiển có cửa sổ chat riêng;
  - gửi file hai chiều, có tiến độ, hủy được, kiểm tra file nguyên vẹn;
  - nghe âm thanh của máy bị điều khiển, bật tắt được;
  - khởi động lại máy từ xa, có hỏi lại;
  - hộp thoại chọn kiểu hiển thị khi kết nối, toàn màn hình, xem một hoặc tất cả màn hình;
  - thu gọn được thanh công cụ;
  - thu nhỏ cửa sổ chính thì chỉ còn biểu tượng ở khay.
- **Bản 0.2.1:** hỏi lại, mặc định là Không, khi thoát app và khi ngắt hoặc đóng cửa sổ điều khiển.
- **Thử app thật trên desktop ẩn** (`tools/e2e`, lệnh `desk` và tệp `page.js`), không chiếm màn hình của người đang dùng máy.

## Đang kẹt

- **Ctrl+Alt+Del:** Windows chỉ nhận phím này từ một dịch vụ chạy quyền hệ thống, nên phải làm cùng phần dịch vụ Windows. Chờ quyết định có làm ngay hay không.

## Chưa thử được

- Bản 0.2.0 giữa hai máy thật. Các phép thử đều có hai đầu trên cùng một máy.
- Khởi động lại từ xa thật: mới thử tới bước gửi lệnh, chưa cho máy nào khởi động lại.
- Xem tất cả màn hình trên máy có hai màn hình thật: mới thử với màn hình giả lập.
- Tự chạy sau khi khởi động lại Windows thật.
- Các máy tự nối lại với ID cũ sau khi cập nhật máy chủ trên Cloudflare (mới thử với máy chủ chạy tại chỗ).
- Tốc độ hình: đạt khoảng 14 hình/giây khi cả hai đầu chạy trên cùng một máy, mục tiêu là 15. Cần đo lại trên hai máy.

## Bước tiếp theo

1. Thử bản 0.2.0 trên hai máy thật.
2. Rút ngắn thêm thời gian kết nối: khoảng 2 giây đang mất vì TURN từ chối lần lượt từng địa chỉ mạng nội bộ.
3. Các phần chưa làm: dịch vụ Windows (Ctrl+Alt+Del, màn hình đăng nhập, hộp thoại UAC) và bản Linux X11. Chi tiết trong [bản thiết kế](docs/superpowers/specs/2026-12-26-vview-design.md).
