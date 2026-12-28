# Tiến độ VView

Cập nhật cuối mỗi buổi làm việc. Không ghi mật khẩu, khóa hay dữ liệu thật của khách vào tệp này.

Cập nhật lần cuối: 2026-12-28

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
- **Bản 0.3.0:**
  - giao diện 8 ngôn ngữ, đổi ngay khi đang dùng;
  - tự nhớ ID và mật khẩu, bấm ô ID hiện danh sách, mật khẩu luôn che;
  - rà soát bảo mật đường kết nối và sửa các điểm yếu, ghi trong [docs/BAO-MAT.md](docs/BAO-MAT.md);
  - đăng nhập bằng Google, Microsoft hoặc mã gửi qua email để điều khiển: mã nguồn xong, **chưa bật** trên máy chủ thật;
  - dịch vụ Windows tùy chọn để điều khiển màn hình đăng nhập, màn hình khóa, UAC và gửi Ctrl+Alt+Del.
- **Bản 0.3.1:** mở bản mới khi bản cũ đang chạy thì app hỏi rồi tự thay bản cũ, giữ nguyên ID và mật khẩu. Trước đây chỉ hiện lại cửa sổ bản cũ nên hai máy thật vẫn chạy 0.1.0. Đã thử thay từ 0.1.0 và 0.3.0. Tiêu đề cửa sổ chính hiện số phiên bản.
- **Bản 0.3.2:**
  - khi bị điều khiển, cửa sổ chính tự thu xuống khay; bỏ bảng đỏ, thay bằng chấm đỏ trên biểu tượng khay, dòng chữ khi rê chuột và thông báo của Windows; **Ngắt** và **Chat** chuyển vào menu của biểu tượng;
  - tệp cài đặt `VView-Setup-0.3.2.exe` tạo biểu tượng ngoài desktop và trong menu Start, gỡ được từ Settings; chính là `vview.exe` mang tên khác. Đã thử cài đè lên 0.1.0 đang chạy, cài lại và gỡ, trong thư mục riêng;
  - thêm hai website vào mục Giới thiệu.
- **Bản 0.3.3:**
  - khung chat trong cửa sổ điều khiển là hộp nhỏ ở góc dưới bên phải, thu được vào mép phải, đếm tin chưa đọc;
  - không còn tự lưu file: bên nhận được hỏi có nhận không và chọn chỗ lưu, áp dụng cho cả hai chiều. Gửi từ bản cũ sang bản này cũng phải chờ đồng ý.
- **Bản 0.3.4:** khung chat trên máy bị điều khiển cũng thu được vào mép phải, đếm tin chưa đọc, và không còn hiện ở thanh tác vụ. Nếu đang thu thì nhãn tự mất khoảng 10 giây sau khi phiên kết thúc.
- **Bản 0.3.5, kết nối và truyền hình:**
  - sửa lỗi làm sập cửa sổ điều khiển mỗi khi một lần nối không thành;
  - mạng im 4 giây thì báo **Mạng chập chờn**, giữ nguyên hình và nối thêm một đường mới song song; đường nào thông trước thì dùng. Phiên cũ chỉ kết thúc khi đường mới đã chạy. Chịu được mất mạng khoảng 28 giây trong cùng một phiên (trước là 12 giây), sau đó thử nối lại 3 phút (trước là 30 giây);
  - máy bị điều khiển phát hiện mất nối với máy chủ sau khoảng 20 giây và thử lại cách nhau nhiều nhất 10 giây (trước là 30 giây cho cả hai);
  - chỉ gửi lượng hình mà đường truyền chở kịp, phần còn lại lấy từ hình mới nhất thay vì xếp hàng hình cũ;
  - cuộn trang thì gửi lệnh dời hình thay cho hình mới; vùng ít màu như chữ gửi dạng PNG, nhẹ hơn và nét ngay; các bản trước 0.3.5 vẫn xem được, theo kiểu cũ;
  - khi dò đường, bỏ qua card mạng ảo và không hỏi TURN về địa chỉ mạng nội bộ;
  - ẩn ảnh nền của máy bị điều khiển trong phiên, trả lại khi kết thúc hoặc ở lần chạy sau nếu bị tắt ngang;
  - nút **–** thu cửa sổ điều khiển xuống thanh tác vụ, dùng được cả khi toàn màn hình.
- **Đo trên đường truyền giả lập** (`VVIEW_BENCH=1 go test ./internal/session -run 'TestSpeed|TestOutage' -v`, bản 0.3.4 → 0.3.5):

  | | 8 Mbit/s, mất 0,5% gói | 2 Mbit/s, mất 2% gói |
  |---|---|---|
  | Hiện đủ màn hình đầu tiên | 1,2–1,9 → 0,3–0,5 giây | 2,9–4,3 → 0,7–1,0 giây |
  | Độ trễ khi cuộn trang | 1,5–1,7 → 0,1 giây | 8 → 0,2–0,4 giây |
  | Hình mỗi giây khi cuộn | 2,6 → 19,7 | 0,5 → 7–14 |

  Mất mạng 4, 10 và 20 giây: phiên vẫn sống, hình đúng lại sau 1–2 giây. Ở bản 0.3.4, mất 25 giây thì phiên chết.
- **Đã dùng chat và gửi file giữa hai máy thật** với bản 0.3.x.
- **Đã thử dịch vụ trên máy thật** (Windows 10, lệnh `e2e secure`): cài, cài đè, tự chạy lại khi bị tắt ngang, gỡ sạch; xem và gửi phím vào màn hình khóa; mở và đóng màn hình Ctrl+Alt+Del. Lần thử thứ hai không thấy màn hình Ctrl+Alt+Del, lặp lại 6 lần sau đó đều đạt; có thể nó đã bị đóng tại máy.
- **Thử app thật trên desktop ẩn** (`tools/e2e`, lệnh `desk` và tệp `page.js`), không chiếm màn hình của người đang dùng máy.

## Đang kẹt

- **Đăng nhập Google, Microsoft, email:** cần chủ dự án tạo OAuth client của Google, đăng ký ứng dụng Microsoft, quyết định gói Workers Paid để gửi email, và đồng ý đưa máy chủ mới lên. Cách làm ghi trong README.
- **Thử hộp thoại UAC thật:** máy phát triển đã bật lại UAC, chờ thử.

## Chưa thử được

- Bản 0.3.5 trên hai máy thật và mạng thật.
- Ẩn ảnh nền trên desktop thật: mới đọc trạng thái ảnh nền của máy phát triển, phần tắt và bật mới thử với bản giả.
- Dịch vụ Windows với hộp thoại UAC, với màn hình đăng nhập sau khi khởi động lại, và trên máy chưa có chính sách cho Ctrl+Alt+Del (`SoftwareSASGeneration`).
- Đăng nhập bằng tài khoản Google và Microsoft thật, và email gửi thật. Mới thử với nhà cung cấp giả và máy chủ tại chỗ.
- Nhìn thấy thông báo của Windows khi bị điều khiển: lệnh gửi không báo lỗi, nhưng máy phát triển đang tắt thông báo nên chưa thấy tận mắt. Menu và chấm đỏ của biểu tượng khay cũng chưa được bấm thử.
- Tệp cài đặt với desktop thật của người dùng.
- Bản dịch 7 ngôn ngữ chưa có người bản ngữ đọc lại.
- Khởi động lại từ xa thật: mới thử tới bước gửi lệnh, chưa cho máy nào khởi động lại.
- Xem tất cả màn hình trên máy có hai màn hình thật: mới thử với màn hình giả lập.
- Tự chạy sau khi khởi động lại Windows thật.
- Các máy tự nối lại với ID cũ sau khi cập nhật máy chủ trên Cloudflare (mới thử với máy chủ chạy tại chỗ).

## Bước tiếp theo

1. Cài dịch vụ lên một máy đang bật UAC, thử hộp thoại UAC và khởi động lại từ xa.
2. Bật đăng nhập trên máy chủ thật khi có đủ thông tin ở phần Đang kẹt.
3. Cài bản 0.3.5 trên **cả hai** máy thật rồi xem tốc độ. Nếu còn mất kết nối, xem `vview.log` của cả hai máy: có ghi nối thẳng hay qua chuyển tiếp, và im bao lâu.
4. Nếu xem phim hay hình động nhiều: truyền bằng H.264 (Media Foundation và WebCodecs). Chữ và cửa sổ thì cách hiện tại đã nhẹ.
5. Chưa làm: bản Linux X11. Chi tiết trong [bản thiết kế](docs/superpowers/specs/2026-12-26-vview-design.md).
