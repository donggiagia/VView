# Bảo mật của VView

Tài liệu này mô tả bản 0.3.0, thêm phần đánh thức từ xa của bản 0.5.0. Đây là kết quả tự rà soát, chưa có đơn vị độc lập kiểm định.

## Đường kết nối được bảo vệ thế nào

- **Mật khẩu không đi qua mạng.** Hai máy dùng CPace để chứng minh cùng biết mật khẩu. Kẻ nghe lén, kể cả người quản lý máy chủ, không lấy được dữ liệu để dò mật khẩu ngoại tuyến. Mỗi lần đoán phải là một lần gọi thật tới máy kia.
- **Thông tin thiết lập kết nối được mã hóa** bằng khóa sinh ra từ bước trên (HKDF, ChaCha20-Poly1305). Máy chủ chỉ chuyển gói kín, không sửa được để chen vào giữa.
- **Hình, phím, âm thanh, chat và file** đi trong kênh WebRTC đã mã hóa (DTLS). Khi phải chuyển tiếp qua TURN, máy chuyển tiếp cũng chỉ thấy dữ liệu đã mã hóa.
- **ID gắn với khóa riêng của từng máy.** Máy khác không nhận được ID đó nếu không có khóa. Chữ ký đăng nhập máy chủ gắn với tên máy chủ, nên máy chủ này không dùng lại được chữ ký ở máy chủ khác.
- **Khóa và mật khẩu đã lưu** được mã hóa bằng DPAPI, gắn với tài khoản Windows đang dùng. **Trên Linux không có lớp mã hóa này:** tệp chỉ được bảo vệ bằng quyền 0600, nên `root` hoặc người cầm ổ đĩa đọc được. Hãy bật mã hóa ổ đĩa nếu máy có thể bị lấy đi.

## Đã sửa trong lần rà soát này

| Điểm yếu | Cách sửa |
|---|---|
| Tệp DLL lạ đặt cạnh `vview.exe` (ví dụ trong Downloads) có thể được nạp | Chỉ nạp thư viện từ thư mục hệ thống của Windows |
| Máy bị điều khiển có ý xấu gửi lệnh giả tới cửa sổ điều khiển | Cửa sổ chỉ nhận những loại lệnh đã liệt kê |
| Máy kia đọc hoặc ghi clipboard khi người điều khiển đang làm việc khác | Clipboard chỉ đồng bộ khi cửa sổ điều khiển đang được dùng |
| Đoán mật khẩu từ nhiều ID khác nhau | Ngoài khóa 5 phút tới 60 phút sau 5 lần sai của mỗi nguồn, cả máy chỉ nhận 30 lần thử mỗi phút và 120 lần mỗi giờ |
| Mở thật nhiều kết nối dở dang để làm nghẽn | Giới hạn 24 cuộc gọi chờ, 8 cuộc từ mỗi nguồn |
| Gửi dồn dập file nhỏ | Giới hạn 100 file mỗi phút |
| Mật khẩu mặc định quá dễ đoán | App từ chối mật khẩu yếu |
| Né giới hạn bằng cách đổi địa chỉ IPv6 | Tính chung cả dải /64 |

File chỉ được lưu khi người nhận bấm đồng ý và chọn chỗ lưu (từ bản 0.3.3). Dữ liệu gửi tới trước khi đồng ý bị từ chối. File nhận được mang dấu "tải từ Internet" của Windows, nên SmartScreen vẫn kiểm tra khi mở.

## Đăng nhập để điều khiển

- Google và Microsoft: trang đăng nhập mở trong trình duyệt, VView không thấy mật khẩu của tài khoản đó. Luồng dùng PKCE và mã trạng thái dùng một lần.
- Email: mã 6 số, có hạn 10 phút, sai 5 lần thì hủy. Máy chủ giới hạn số thư theo địa chỉ, theo máy và theo nguồn.
- Đăng nhập được gắn với khóa của máy và hết hạn sau 180 ngày.
- Đăng nhập là lớp thêm vào, không thay mật khẩu của máy bị điều khiển.
- Máy chủ là bên kiểm tra đăng nhập. Chỉ khi máy chủ bật chế độ bắt buộc thì mọi người điều khiển mới phải đăng nhập.

## Dịch vụ cho màn hình đăng nhập, khóa máy và UAC

Phần này không có sẵn. Người dùng phải bấm cài và đồng ý trong hộp thoại UAC.

- Dịch vụ chạy bằng quyền hệ thống từ `Program Files\VView`, nơi chỉ quản trị viên ghi được. Nó không đọc cấu hình hay biến môi trường của người dùng thường.
- Dịch vụ chỉ nghe lệnh từ tài khoản Windows đã cài nó. App kiểm tra đầu bên kia đúng là hệ thống trước khi gửi mật khẩu.
- Khi app đang chạy, dịch vụ chỉ nhận đúng ID đang điều khiển máy qua app. Phiên chính kết thúc thì phần này kết thúc theo.
- Khi chưa ai đăng nhập Windows (ví dụ vừa khởi động lại), dịch vụ nhận kết nối bằng ID và mật khẩu của máy.
- Nếu tài khoản Windows khác đang đăng nhập, dịch vụ không cho xem.
- Bấm **Thoát** trong app thì dịch vụ cũng ngừng nhận kết nối, kể cả sau khi khởi động lại, cho tới khi mở lại VView.
- Dịch vụ không nhận file, chat, âm thanh và clipboard.
- VView không hạ mức UAC và không tắt màn hình bảo vệ của Windows. Với Ctrl+Alt+Del, nếu Windows chưa đặt chính sách thì dịch vụ bật cho đúng lần bấm đó rồi trả lại. Nếu quản trị viên đã cấm thì giữ nguyên.

**Cần cân nhắc:** khi đã cài dịch vụ, ai có ID và mật khẩu của máy cũng bấm được **Có** trong hộp thoại UAC, tức là có quyền quản trị. Hãy dùng mật khẩu dài và chỉ cài trên máy thật sự cần.

## Đánh thức từ xa (bản 0.5.0)

Phần này mặc định tắt.

- Khi bật, máy tạo một khóa ngẫu nhiên 256 bit. Khóa chỉ tới hai nơi: điện thoại, qua mã QR; và máy điều khiển, qua phiên đã mã hóa sau khi chứng minh đúng mật khẩu. Máy chủ không bao giờ thấy khóa.
- Mỗi lệnh gọi được ký bằng khóa đó (HMAC-SHA256), kèm giờ và số ngẫu nhiên. Điện thoại bỏ qua lệnh giả, lệnh lặp lại và lệnh lệch quá 15 phút.
- Máy chủ chỉ thấy một tên ngẫu nhiên suy ra từ khóa, không biết tên đó thuộc ID nào. Máy chủ giới hạn số lần gọi như số lần kết nối.
- Điện thoại không xem hay điều khiển được máy nào. Nó chỉ gửi được lệnh đánh thức vào mạng của nó.
- Ai chụp được mã QR, hoặc từng kết nối bằng đúng mật khẩu khi chức năng đang bật, thì gọi được máy dậy, nhưng vẫn phải có mật khẩu mới vào được. Đổi mật khẩu **không** thu hồi quyền này; tắt rồi bật lại thì khóa cũ hết dùng, và phải quét lại mã.
- Khóa lưu trên máy được bảo vệ như mật khẩu. Trên điện thoại, khóa nằm trong vùng riêng của app và không được sao lưu lên mạng.
- Gói Wake-on-LAN không có mật khẩu, đó là cách chuẩn này hoạt động: thiết bị nào trong cùng mạng nội bộ cũng gọi máy dậy được, có VView hay không.

## Rủi ro còn lại

- **Phần mềm độc hại chạy dưới cùng tài khoản Windows** đọc được dữ liệu VView của tài khoản đó. Nếu máy có cài dịch vụ, nó cũng có thể giả làm app để ra lệnh cho dịch vụ và qua đó lấy quyền quản trị.
- **Chữ ký kiểu cũ vẫn được máy chủ chấp nhận** để các bản trước 0.3.0 còn dùng được. Một máy chủ xấu mà máy từng kết nối có thể mượn chữ ký đó để chiếm chỗ của ID, làm máy không gọi được. Mật khẩu vẫn an toàn. Bỏ kiểu cũ khi mọi máy đã cập nhật.
- **Người quản lý máy chủ** biết ID nào gọi ID nào, vào lúc nào, địa chỉ IP, và email nếu có đăng nhập.
- **Chưa có chữ ký số** cho `vview.exe`. Hãy đối chiếu với `SHA256SUMS.txt`.
- **Thư viện CPace** (`filippo.io/cpace`) còn ở mức thử nghiệm, chưa được kiểm định độc lập.

## Đã kiểm tra bằng gì

- Phép thử tự động cho phần kết nối, khóa khi đoán sai, đăng nhập và dịch vụ.
- Gửi dữ liệu ngẫu nhiên vào phần đọc lệnh, file và chat: không gây lỗi.
- `govulncheck` và `npm audit`: không có lỗ hổng đã biết tại thời điểm kiểm tra (12/2026).
- Dịch vụ: đã cài trên một máy Windows 10 thật, thử màn hình khóa, Ctrl+Alt+Del, tự chạy lại khi bị tắt ngang, cài đè và gỡ sạch. **Chưa** thử hộp thoại UAC, màn hình đăng nhập sau khi khởi động lại, và trường hợp Windows chưa đặt chính sách cho Ctrl+Alt+Del.
