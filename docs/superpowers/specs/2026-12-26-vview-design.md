# VView – Bản thiết kế

Ngày: 2026-12-26 · Trạng thái: **đã duyệt 2026-12-26**  · Cập nhật 2: máy chủ trung gian chuyển sang VPS có sẵn, thêm máy thử Linux, chưa ký số · Cập nhật 3: chủ dự án chọn Cloudflare cho máy chủ trung gian

Ký hiệu: **[Yêu cầu]** là điều chủ dự án đã nói. **[Đề xuất]** là lựa chọn của người thiết kế, sửa được.

## 1. Mục đích

App nhỏ gọn để xem và điều khiển máy tính từ xa giữa hai máy, cách dùng giống TeamViewer/UltraViewer: nhập ID và mật khẩu rồi kết nối. **[Yêu cầu]**

Cách hiểu của người thiết kế: dùng để vào máy của mình hoặc của khách, kể cả khi không có ai ngồi ở máy đó. Vì vậy, độ tin cậy khi không người trực (tự chạy, tự hồi phục, giữ mật khẩu) quan trọng hơn hình ảnh thật mượt.

## 2. Phạm vi

### Có trong bản này **[Yêu cầu]**
- Chạy trên Windows và Linux. Linux hỗ trợ X11 trước.
- Kết nối bằng ID và mật khẩu, xem và điều khiển màn hình.
- Lưu mật khẩu mặc định.
- Tùy chọn tự chạy cùng Windows.
- App bị thoát do lỗi thì tự chạy lại với mật khẩu cũ.
- Gửi file, chat, âm thanh.
- Điều khiển màn hình đăng nhập Windows và hộp thoại UAC.

### Có thêm **[Đề xuất]**
- Copy/paste văn bản giữa hai máy.
- Chọn màn hình khi máy kia có nhiều màn hình.
- Nút gửi Ctrl+Alt+Del.

### Không làm trong bản này
- Wayland, macOS, điện thoại.
- Màn hình đăng nhập của Linux.
- Danh bạ, tài khoản người dùng, ghi hình phiên, in từ xa.
- Nhiều người cùng điều khiển một máy. Một máy có thể mở nhiều cửa sổ để điều khiển nhiều máy khác.
- Xem phim hoặc chơi game mượt qua VView.

### Điều phải tránh
- Người lạ vào được máy nhờ đoán ID và mật khẩu.
- Máy bị điều khiển mà người ngồi trước máy không biết.
- Người dùng bấm Thoát mà app vẫn âm thầm nhận kết nối.

## 3. Trải nghiệm

### Cửa sổ chính

```
┌─ VView ─────────────────────────────────────────┐
│ CHO PHÉP ĐIỀU KHIỂN      │ ĐIỀU KHIỂN MÁY KHÁC   │
│ ID:        123 456 789 ⧉ │ ID:       [_________] │
│ Mật khẩu:  ••••••   👁 ↻  │ Mật khẩu: [_________] │
│ [Đặt mật khẩu mặc định]  │ ☐ Nhớ mật khẩu        │
│                          │          [ Kết nối ]  │
│ ☑ Chạy cùng Windows      ☑ Tự chạy lại khi lỗi   │
│ ● Sẵn sàng kết nối                               │
└──────────────────────────────────────────────────┘
```

Đóng cửa sổ bằng nút X thì app thu xuống khay hệ thống. Muốn tắt hẳn thì chọn **Thoát** ở biểu tượng khay.

### Giới thiệu **[Yêu cầu]**
Menu **Giới thiệu** có ở cửa sổ chính và ở biểu tượng khay, hiện tên app, phiên bản và nguyên văn dòng:

> (C)Copyright 2027 by David Le. Phone/Zalo/Whatsapp: +84909727011 - E-mail: donggiagia68@gmail.com

### Cửa sổ điều khiển

```
┌─ 123 456 789 ───────────────────────────────────┐
│ [Màn hình ▾][Vừa khung][Ctrl+Alt+Del][Gửi file] │
│ [Chat F1][🔊 Âm thanh]                 [Ngắt]   │
│                                                 │
│              (màn hình máy kia)                 │
└─────────────────────────────────────────────────┘
```

### Trên máy bị điều khiển
Góc màn hình luôn hiện bảng nhỏ "Đang được điều khiển từ xa" kèm nút **Chat** và **Ngắt**. Không có tùy chọn ẩn bảng này. **[Đề xuất]**

## 4. Quy tắc hoạt động

### ID và mật khẩu
- ID gồm 9 chữ số, do máy chủ trung gian cấp một lần và gắn với khóa riêng của máy. Máy khác không thể chiếm ID đó.
- Mỗi lúc chỉ có **một** mật khẩu có hiệu lực: mật khẩu mặc định nếu đã đặt, nếu chưa thì mật khẩu ngẫu nhiên 8 ký tự (bỏ các ký tự dễ nhầm như 0/O, 1/l).
- Mật khẩu mặc định tối thiểu 8 ký tự, giữ nguyên cho tới khi người dùng đổi hoặc xóa.

| Tình huống | Mật khẩu ngẫu nhiên | Mật khẩu mặc định |
|---|---|---|
| App lỗi, tự chạy lại | Giữ nguyên | Giữ nguyên |
| Khởi động lại máy, mất điện | Giữ nguyên | Giữ nguyên |
| Bấm Thoát rồi mở lại | Tạo mới | Giữ nguyên |
| Bấm ↻ | Tạo mới | Không áp dụng (nút bị ẩn) |

- Windows: mật khẩu mã hóa bằng DPAPI, tệp chỉ SYSTEM và Administrators đọc được.
- Linux: tệp chỉ chủ tài khoản đọc được (quyền 0600). Mức này yếu hơn Windows và phải ghi rõ trong hướng dẫn.

### Tự chạy cùng Windows
Yêu cầu có hai phần: app tự chạy **sau khi đăng nhập**, và điều khiển được **màn hình đăng nhập**. Để làm được phần sau thì phải có thứ gì đó chạy **trước** khi đăng nhập. Vì vậy:
- **Dịch vụ nền** khởi động cùng Windows, không có giao diện, và nhận được kết nối ngay ở màn hình đăng nhập.
- **Cửa sổ/biểu tượng khay** tự chạy sau khi đăng nhập.
- Ô "Chạy cùng Windows" bật hoặc tắt cả hai. Mặc định bật khi cài đặt.

### Tự chạy lại khi lỗi
- Tiến trình nào của VView thoát ngoài ý muốn thì được mở lại sau 3 giây, với ID và mật khẩu cũ.
- Lỗi quá 5 lần trong 1 phút thì giãn dần thời gian chờ, tối đa 60 giây, và ghi nhật ký. Không bỏ cuộc hẳn.
- Dịch vụ nền tự chết thì Windows mở lại (cấu hình phục hồi của dịch vụ).
- Bấm **Thoát** là chủ động: ngừng nhận kết nối, kể cả ở dịch vụ nền, cho tới khi mở lại app hoặc khởi động lại Windows (nếu ô "Chạy cùng Windows" đang bật).
- Mất mạng thì tự nối lại với máy chủ trung gian. Phiên đang điều khiển thử nối lại trong 30 giây.

### Hai cách dùng trên Windows
- **Cài đặt** (cần quyền quản trị một lần): đủ mọi tính năng.
- **Chạy trực tiếp không cài**: dùng được mọi thứ, trừ màn hình đăng nhập, UAC và cửa sổ chạy quyền quản trị. App phải nói rõ giới hạn này trên giao diện.

### Gửi file
- Gửi hai chiều bằng nút hoặc kéo thả, có tiến độ và nút hủy.
- Người nhận phải đồng ý từng file và chọn chỗ lưu (từ bản 0.3.3; trước đó file tự vào `Downloads/VView`). Chỉ ghi đè khi người nhận đồng ý ghi đè.
- Ghi file bằng quyền của người đang đăng nhập, không dùng quyền SYSTEM. Chưa ai đăng nhập thì không gửi được file, và app báo lý do.
- Tên file nhận được phải loại bỏ đường dẫn, để không thể ghi ra ngoài thư mục nhận.

### Chat
- Bật/tắt bằng F1 trong cửa sổ điều khiển. Tin đến thì cửa sổ chat tự hiện ở máy kia.
- Không lưu nội dung sau khi phiên kết thúc.

### Âm thanh
- Truyền âm thanh **đang phát trên máy bị điều khiển** sang máy điều khiển. Không thu micro.
- Mặc định tắt, bật bằng nút trên thanh công cụ. Tối đa khoảng 400 kbps.

### Màn hình đăng nhập và UAC
- Hình và thao tác tự chuyển theo khi Windows đổi sang màn hình đăng nhập, khóa máy hoặc UAC, không cần kết nối lại.
- Không hạ mức bảo vệ UAC của Windows và không tắt "secure desktop".
- Nút Ctrl+Alt+Del cần chính sách Windows `SoftwareSASGeneration` cho phép dịch vụ. Bộ cài hỏi trước khi bật, và trả lại giá trị cũ khi gỡ.

## 5. An toàn
- Mật khẩu không bao giờ gửi qua mạng. Hai máy dùng giao thức PAKE để chứng minh cùng biết mật khẩu, nên máy chủ trung gian không đọc được và không dò ngoại tuyến được.
- Xác thực mật khẩu xong mới mở kênh truyền trực tiếp. Thông tin thiết lập kênh được mã hóa bằng khóa vừa tạo, nên máy chủ trung gian không chen vào giữa được.
- Sai 5 lần từ một nguồn thì khóa nguồn đó 5 phút, các lần sau tăng dần. Có thêm giới hạn tổng số lần thử mỗi phút trên mỗi máy, để tránh dò từ nhiều nguồn.
- Dịch vụ chạy quyền SYSTEM nên kênh nội bộ giữa dịch vụ và giao diện chỉ nhận người dùng đang đăng nhập trên chính máy đó.
- Nhật ký ghi thời điểm, ID kết nối tới, kết quả. Không ghi mật khẩu, phím bấm, nội dung chat hay clipboard.

## 6. Kiến trúc

```
Máy điều khiển ◄──── kênh trực tiếp, mã hóa đầu cuối ────► Máy bị điều khiển
      │        (không nối thẳng được thì đi qua TURN)           │
      └──────────► Máy chủ trung gian (Cloudflare)   ◄──────────┘
                   cấp ID, giúp hai máy tìm nhau, TURN dự phòng
```

**Máy chủ trung gian** (thư mục `cloudflare`): một Worker nhận kết nối và một Durable Object tên `Hub` để các máy gặp nhau. Việc của nó: cấp ID, báo máy nào đang trực tuyến, chuyển các gói bắt tay, và xin mã TURN của Cloudflare Realtime. ID lưu trong SQLite của Durable Object. Khi không ai liên lạc, Hub được gỡ khỏi bộ nhớ mà các kết nối vẫn giữ, nên thời gian chờ không tính vào hạn mức. Một Hub đủ cho quy mô hiện tại, cần chia nhỏ nếu lên tới hàng nghìn máy. `vview-server` viết bằng Go nói cùng giao thức, giữ lại để thử trong mạng nội bộ và làm phương án dự phòng. Địa chỉ máy chủ đổi được trong phần cài đặt của app.

**Kênh truyền** (WebRTC): ưu tiên nối thẳng hai máy, không được thì đi qua TURN của Cloudflare. Dữ liệu đi qua TURN vẫn được mã hóa đầu cuối. Mã TURN ngắn hạn chỉ cấp khi máy bị điều khiển đã xác thực xong người kết nối, để người lạ không dùng ké băng thông.

**App**: một tệp chạy, nhiều vai trò.

| Vai trò | Quyền | Việc |
|---|---|---|
| Dịch vụ | SYSTEM, chạy cùng Windows | Giữ ID, mật khẩu, kết nối mạng; giám sát và mở lại các vai trò khác |
| Tác tử màn hình | SYSTEM, trong phiên đang hiển thị | Chụp màn hình, thu âm thanh, gõ phím/chuột, theo dõi chuyển sang UAC/đăng nhập |
| Giao diện | Người dùng | Cửa sổ chính, khay, bảng báo, chat, file, clipboard |
| Cửa sổ điều khiển | Người dùng | Hiện màn hình máy kia, gửi thao tác |

Trên Linux không có dịch vụ SYSTEM: mọi thứ chạy bằng quyền người dùng, systemd (cấp người dùng) lo tự chạy và tự mở lại.

## 7. Các phương án đã cân nhắc

**Máy chủ trung gian** **[Đề xuất]**
1. VPS CentOS 7 có sẵn – đề xuất ở bản cập nhật 2. Không thêm chi phí hay hạn mức của bên thứ ba, cùng ngôn ngữ với app, chạy thử được ngay trên máy phát triển. Đổi lại: CentOS 7 đã hết hỗ trợ bảo mật, VPS tắt thì không kết nối mới được, và băng thông dự phòng phụ thuộc gói VPS.
2. **Cloudflare** – được chọn ngày 2026-12-26 **[Yêu cầu]**. Không phải trông coi máy chủ và không phụ thuộc CentOS 7 đã hết hỗ trợ. Đổi lại: có hạn mức (miễn phí 100.000 yêu cầu/ngày và 1.000 GB chuyển tiếp/tháng), phụ thuộc tài khoản Cloudflare, phần máy chủ viết bằng TypeScript.
3. Chỉ mạng nội bộ – đơn giản nhất, nhưng không dùng được qua Internet.

**Đường truyền hình ảnh** **[Đề xuất]**
1. **Nối thẳng, dự phòng qua TURN** – được chọn. Trễ thấp hơn, máy chủ gần như không tải.
2. Mọi thứ đi qua máy chủ – đơn giản hơn, nhưng chậm hơn và nhanh hết hạn mức.

**Công nghệ app** **[Đề xuất]**
1. **Go** – được chọn. Một tệp chạy, nhẹ, dễ gọi API của Windows.
2. Electron – làm giao diện nhanh, nhưng nặng, trái với yêu cầu gọn nhẹ.
3. Rust – nhẹ nhất, nhưng phát triển chậm hơn.

## 8. Ràng buộc đã kiểm tra (2026-12-26)
- VPS CentOS 7 (chỉ khi dùng phương án dự phòng): Go (từ 1.24) cần nhân Linux 3.2 trở lên, CentOS 7 dùng nhân 3.10 nên đủ. CentOS 7 ngừng nhận bản vá bảo mật từ 30/06/2024. VView không để lộ mật khẩu hay hình ảnh cho VPS, nhưng VPS bị chiếm thì dịch vụ có thể bị ngắt hoặc phá. Nên chuyển sang hệ điều hành còn hỗ trợ khi thuận tiện.
- Cũng với phương án dự phòng, VPS cần địa chỉ IP công khai và mở được cổng cho VView (cả TCP lẫn UDP). Chưa kiểm tra. Số cổng cụ thể chốt trong kế hoạch.
- Xubuntu 24.04 dùng Xfce, phù hợp với hướng làm X11 trước. Cần xác nhận trên máy thật rằng phiên đăng nhập là X11.
- Màn hình UAC/đăng nhập chỉ mở cho một số ít tài khoản, trong đó có LocalSystem. Vì vậy bắt buộc phải có dịch vụ nền.
- Máy phát triển: Windows 10, chưa có Go. Không cần cài Linux trên máy này vì đã có máy Xubuntu 24.04 để chạy thử.
- **[Yêu cầu]** Tạm thời chưa mua chữ ký số, nên SmartScreen hoặc phần mềm diệt virus có thể cảnh báo. Kèm mã băm SHA-256 cho mỗi bản phát hành và hướng dẫn cài khi bị cảnh báo. Không hướng dẫn tắt phần mềm diệt virus. Quy trình đóng gói chừa sẵn bước ký để thêm sau.

## 9. Thứ tự làm
Mỗi giai đoạn kết thúc bằng một bản chạy được.
1. **Lõi trên Windows**: máy chủ trung gian (chạy thử trên máy phát triển), ID/mật khẩu, xem và điều khiển, clipboard, tự chạy, tự mở lại.
2. **Dịch vụ Windows**: bộ cài, màn hình đăng nhập, UAC, Ctrl+Alt+Del.
3. **Gửi file và chat.**
4. **Âm thanh.**
5. **Linux X11**, đích chính là Xubuntu 24.04, cả hai vai trò điều khiển và bị điều khiển.

Đưa máy chủ trung gian lên Cloudflare là bước riêng sau giai đoạn 1, phải hỏi chủ dự án trước. Đã làm ngày 2026-12-26, địa chỉ `vview.donggiagia.com`.

## 10. Tiêu chí hoàn thành
- Hai máy ở hai mạng khác nhau kết nối được bằng ID và mật khẩu, không mở cổng modem.
- Tắt đột ngột bất kỳ tiến trình nào của VView: trong 10 giây máy nhận kết nối lại, với đúng ID và mật khẩu cũ.
- Khởi động lại Windows, chưa đăng nhập: từ máy khác vào được và gõ được mật khẩu Windows.
- Hộp thoại UAC hiện ra: thấy được và bấm được từ xa, không rớt phiên.
- Bấm Thoát: máy khác không kết nối được nữa.
- Nhập sai 5 lần: bị khóa. Mật khẩu không xuất hiện trong nhật ký hay dữ liệu mạng.
- File 1 GB gửi tới nơi, mã băm hai bên trùng nhau.
- Âm thanh nghe được, trễ dưới 1 giây trong mạng nội bộ.
- Công việc văn phòng ở độ phân giải 1440×900 trong mạng nội bộ: ít nhất 15 hình/giây khi cuộn trang.
- Khi chờ, CPU dưới 1%. Bộ cài dưới 30 MB.
- Bản Linux đạt các tiêu chí tương ứng trên máy Xubuntu 24.04. Chưa chạy thử được thì phải ghi rõ là chưa kiểm chứng.
- Máy chủ trung gian chạy ổn định trên Cloudflare, và các máy tự nối lại với ID cũ sau khi máy chủ được cập nhật.

## 11. Để người làm tự quyết
Thư viện giao diện và cách nén hình/âm thanh (miễn đạt tiêu chí ở mục 10), thư viện PAKE (ưu tiên bản theo sát chuẩn và có bộ kiểm thử; ghi rõ nếu chưa được kiểm định độc lập), định dạng gói tin, công cụ tạo bộ cài, cấu trúc mã nguồn.
