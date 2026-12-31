# VView

Xem và điều khiển máy tính từ xa bằng ID và mật khẩu. Đây là bản 0.4.1, chạy trên Windows 10/11 64-bit và Xubuntu/Ubuntu 24.04 64-bit với màn hình X11. Windows và Linux điều khiển được lẫn nhau.

(C)Copyright 2027 by David Le. Phone/Zalo/Whatsapp: +84909727011 - E-mail: donggiagia68@gmail.com

## Tải về

| Hệ điều hành | Tệp tải về (bản 0.4.1) |
|---|---|
| Windows 10/11 64-bit | [VView-Setup-0.4.1.exe](https://github.com/donggiagia/VView/releases/download/v0.4.1/VView-Setup-0.4.1.exe) |
| Xubuntu/Ubuntu 24.04 64-bit, màn hình X11 | [vview_0.4.1_amd64.deb](https://github.com/donggiagia/VView/releases/download/v0.4.1/vview_0.4.1_amd64.deb) |

Các bản khác và mã kiểm tra SHA-256: [trang phát hành](https://github.com/donggiagia/VView/releases/). Cách cài ở hai phần **Cài đặt và gỡ** (Windows) và **Trên Xubuntu và Ubuntu** bên dưới.

## Có gì trong thư mục `dist`

| Tệp | Dùng để |
|---|---|
| `VView-Setup-<phiên bản>.exe` | Tệp cài đặt, tạo biểu tượng VView ngoài desktop |
| `vview.exe` | Cùng app đó, chạy thẳng không cần cài |
| `vview_<phiên bản>_amd64.deb` | Tệp cài đặt cho Xubuntu và Ubuntu |
| `vview-server.exe` | Máy chủ trung gian để thử trong mạng nội bộ, giúp hai máy tìm thấy nhau |
| `SHA256SUMS.txt` | Mã kiểm tra để biết tệp có bị sửa hay không |

## Cài đặt và gỡ

Mở `VView-Setup-<phiên bản>.exe` rồi bấm **Có**. App được cài cho tài khoản Windows đang dùng, không cần quyền quản trị, có biểu tượng ngoài desktop và trong menu Start, rồi tự mở. ID, mật khẩu và các máy đã lưu của bản đang dùng vẫn giữ nguyên.

Gỡ trong **Settings > Apps** của Windows. App hỏi riêng có xóa luôn ID, mật khẩu và các máy đã lưu không, mặc định là **Không**.

## Trên Xubuntu và Ubuntu

Mở Terminal trong thư mục chứa tệp `.deb` rồi chạy:

```bash
sudo apt install ./vview_0.4.1_amd64.deb
```

Lệnh này tự tải các thư viện còn thiếu. Sau đó mở **VView** trong menu ứng dụng. Cập nhật bằng đúng lệnh trên với tệp mới, rồi **Thoát** VView và mở lại. Gỡ bằng `sudo apt remove vview`; ID, mật khẩu và các máy đã lưu vẫn còn trong `~/.local/share/VView`.

Kiểm tra máy có đủ những gì VView cần hay không:

```bash
vview --check
```

Lệnh này thử màn hình, chuột phím, bảng tạm, âm thanh, khay, cửa sổ và mạng trong khoảng 20 giây, rồi ghi kết quả vào tệp `VView-log-….txt` trong thư mục đang đứng.

Khác với bản Windows:

- Chỉ chạy khi đăng nhập bằng phiên **X11** (Xubuntu 24.04 mặc định là X11). Ubuntu thường mặc định dùng Wayland: ở màn hình đăng nhập, bấm hình bánh răng và chọn **Ubuntu on Xorg**.
- Không điều khiển được màn hình đăng nhập và màn hình khóa. Sau khi khởi động lại từ xa phải có người đăng nhập tại máy.
- Mật khẩu và khóa lưu trên máy **không được mã hóa**, chỉ được bảo vệ bằng quyền tệp: tài khoản khác không đọc được, nhưng ai có quyền `root` hoặc cầm ổ đĩa thì đọc được.

## Khi gặp lỗi: gửi nhật ký

Trên **cả hai máy**, bấm **Giới thiệu** rồi **Lưu nhật ký lỗi**. App tạo một tệp `VView-log-….txt` trong thư mục Downloads và mở thư mục đó. Gửi hai tệp này cho người hỗ trợ, kèm giờ xảy ra lỗi.

Trong tệp có: phiên bản, thông tin hệ điều hành và loại mạng, địa chỉ máy chủ VView, từng bước kết nối mất bao lâu, nối thẳng hay qua chuyển tiếp, lúc nào mạng im hoặc đứt, tốc độ mỗi phút, và lỗi của app. **Không có** mật khẩu, nội dung chat, phím đã gõ, nội dung sao chép và tên file. ID chỉ ghi ba số cuối, địa chỉ IP, email và tên người dùng được che.

## Dùng qua Internet

Mở VView trên hai máy. App tự dùng máy chủ `vview.donggiagia.com` và hiện ID sau vài giây. Trên máy điều khiển, nhập ID và mật khẩu của máy kia rồi bấm **Kết nối**.

Máy đã kết nối được lưu lại cùng mật khẩu (mã hóa trên máy). Lần sau bấm vào ô **ID** để chọn từ danh sách, mật khẩu luôn được che. Bỏ chọn **Nhớ mật khẩu** nếu không muốn lưu.

Đổi ngôn ngữ ở góc dưới cửa sổ chính, có hiệu lực ngay: Việt, Anh, Trung, Nhật, Hàn, Nga, Pháp, Đức.

Bản tự biên dịch chưa có sẵn địa chỉ này: bấm **Máy chủ** và nhập `vview.donggiagia.com`, hoặc xem phần **Tự biên dịch**.

## Cập nhật lên bản mới

Cách gọn nhất là mở tệp cài đặt của bản mới, kể cả khi VView đang chạy.

Nếu dùng bản không cài: chép `vview.exe` mới vào một thư mục khác với bản cũ rồi mở lên. Nếu bản cũ đang chạy, app hỏi có chuyển sang bản mới không. Bấm **Có** thì bản cũ được tắt, ID, mật khẩu và các máy đã lưu vẫn giữ nguyên. Sau đó xóa tệp cũ để khỏi mở nhầm. Số phiên bản hiện trên tiêu đề cửa sổ chính.

## Trong cửa sổ điều khiển

Khi vừa kết nối, app hỏi cách hiển thị: cửa sổ bình thường, phóng to hoặc toàn màn hình. Nếu máy kia có nhiều màn hình thì chọn xem từng màn hình hay tất cả cùng lúc. Đổi lại lúc nào cũng được trên thanh công cụ. Bấm **Thu gọn** để ẩn thanh này cho hình rộng hơn, bấm **Thanh công cụ** ở mép trên để hiện lại. Khi toàn màn hình, thanh luôn thu gọn sẵn. Nút **–** cạnh nút **Ngắt** thu cả cửa sổ xuống thanh tác vụ, kể cả khi đang toàn màn hình; phiên vẫn giữ, bấm vào biểu tượng ở thanh tác vụ để mở lại.

Khi mạng chập chờn, hình vẫn giữ nguyên và app báo **Mạng chập chờn, đang tìm đường nối khác…** trong lúc tự nối lại. Mất hẳn thì app thử lại trong 3 phút. Trong lúc đó có nút **Kết nối lại** để nối ngay và nút **Đóng**. Gập laptop hoặc để máy ngủ thì phiên bị ngắt, mở máy lên app tự nối lại.

- **Chat (F1):** mở khung chat nhỏ ở góc dưới bên phải. Bấm **»** để thu vào mép phải, chỉ còn nhãn **Chat** kèm số tin chưa đọc; bấm nhãn đó để mở lại. Trên máy bị điều khiển, cửa sổ chat tự hiện khi có tin nhắn hoặc file, hoặc chọn **Chat và gửi file** trong menu của biểu tượng ở khay. Cửa sổ này nằm trên các cửa sổ khác, không hiện ở thanh tác vụ, và cũng có nút **»** để thu vào mép phải. Nội dung chat không được lưu lại.
- **Gửi file:** cả hai bên đều gửi được bằng nút **Gửi file** hoặc kéo thả file vào cửa sổ. Bên nhận luôn được hỏi có nhận không, và nếu nhận thì chọn chỗ lưu. Khi có nhiều file, chọn **Không hỏi lại với các file gửi tiếp trong phiên này** để các file sau vào cùng thư mục. Không trả lời thì file không được lưu. Nếu không có ai ngồi ở máy kia, người điều khiển tự bấm nhận trên màn hình của máy đó. Muốn gửi thư mục thì nén lại trước.
- **Âm thanh:** nghe tiếng đang phát trên máy kia, mặc định tắt. App không thu micro. Nút này không làm máy kia im tiếng.
- **Phím đặc biệt, Khởi động lại máy kia:** app hỏi lại trước khi khởi động lại máy, rồi tự nối lại trong vòng 15 phút. Nếu máy đó không cài dịch vụ (phần dưới) thì phải có người đăng nhập Windows tại máy trước.

Các chức năng này cần bản 0.2.0 trở lên trên cả hai máy. Nút nào máy kia chưa hỗ trợ sẽ bị mờ.

## Màn hình đăng nhập, màn hình khóa và UAC

Windows chỉ cho một dịch vụ hệ thống thấy các màn hình này, nên cần cài thêm **trên máy bị điều khiển**:

1. Mở VView, bấm **Màn hình khóa** ở góc dưới, rồi bấm **Cài dịch vụ**.
2. Bấm **Có** khi Windows hỏi quyền quản trị.

Sau đó người điều khiển dùng được màn hình đăng nhập, màn hình khóa, hộp thoại UAC và phím **Ctrl + Alt + Del** trong mục phím đặc biệt. Cả hai máy cần bản 0.3.0. Khi cập nhật VView, vào lại chỗ này bấm **Cài lại**. Gỡ bằng nút **Gỡ dịch vụ** ở cùng chỗ.

Khi đã cài, ai có ID và mật khẩu của máy cũng bấm được **Có** trong hộp thoại UAC, nên hãy đặt mật khẩu khó đoán. Chi tiết trong [tài liệu bảo mật](docs/BAO-MAT.md).

## Đánh thức máy từ xa

Có từ bản 0.5.0, cho cả Windows và Linux. Máy cứ ngủ, chỉ dậy khi được gọi. Lệnh gọi máy dậy (Wake-on-LAN) không đi qua Internet được, nên ở chỗ máy đó cần một điện thoại Android luôn bật, cắm sạc, dùng Wi-Fi của cùng modem. Một điện thoại gọi được nhiều máy trong cùng mạng.

1. Trên máy cần đánh thức (cắm dây LAN), bấm **Đánh thức từ xa** rồi **Cho phép đánh thức từ xa**. Windows hỏi quyền quản trị một lần. Mạng có thể ngắt vài giây.
2. Cài `VView-Wake.apk` trên điện thoại, bấm **Quét mã QR** và đưa vào mã trên máy tính. Bấm **Cho phép chạy nền**.
3. Từ máy sẽ gọi, kết nối vào máy đó một lần với **Nhớ mật khẩu** được chọn. VView nhận khóa đánh thức trong lần kết nối này.

Về sau, khi máy kia đang ngủ, bấm **Kết nối** như thường. App hiện nút **Đánh thức**; bấm nút đó thì điện thoại gọi máy dậy và VView tự nối lại, thử trong 3 phút.

Sau khi được gọi dậy, máy thức ít nhất 10 phút. Có người điều khiển thì máy thức tới 30 phút sau khi người đó thoát. Khi GitHub Actions runner đang chạy việc thì máy không tự ngủ.

Thử tại chỗ: cho máy ngủ rồi bấm **Gọi dậy ngay** trong app trên điện thoại. Nếu máy không dậy, bật Wake-on-LAN trong BIOS. Trên máy Dell, mục này có thể tên là **Wake on LAN**, và cần tắt **Deep Sleep Control**.

Giới hạn: máy tắt hẳn hoặc mất điện có thể không gọi được; máy chỉ dùng Wi-Fi thường không gọi được. Trên Linux cần NetworkManager, và VView không mở được màn hình khóa. App điện thoại cài bằng tệp APK, mã nguồn trong thư mục `android`, có tiếng Việt và tiếng Anh.

## Chạy thử trong mạng nội bộ

1. Chọn một máy làm máy chủ, xem địa chỉ IP của nó bằng `ipconfig` (ví dụ `192.168.1.10`), rồi chạy lệnh sau với IP đó:

   ```powershell
   .\vview-server.exe -public-ip 192.168.1.10 -allow-private-peers
   ```

   Khi Windows hỏi về tường lửa, cho phép ở mạng riêng (Private). `-allow-private-peers` chỉ dùng khi thử trong mạng nội bộ, đừng dùng trên máy chủ ngoài Internet.

2. Mở `vview.exe` trên hai máy. Bấm **Máy chủ**, nhập `192.168.1.10:8750`.
3. Trên máy điều khiển, nhập ID và mật khẩu của máy kia rồi bấm **Kết nối**.

Dữ liệu của máy chủ nằm trong `vview-ids.json`. Giữ tệp này thì các máy giữ nguyên ID.

## Máy chủ trung gian trên Cloudflare

Thư mục `cloudflare` là bản máy chủ chạy trên Cloudflare Workers, để hai máy khác mạng gặp được nhau. Nó làm cùng việc với `vview-server.exe`, app dùng bản nào cũng được. Mỗi máy chủ cấp ID riêng, nên đổi máy chủ thì ID của các máy cũng đổi.

Cần Node.js 22.19 trở lên. Lần đầu, chạy trong thư mục `cloudflare`:

```powershell
npm install
```

| Việc | Lệnh |
|---|---|
| Chạy tại chỗ ở cổng 18787 | `npx cf dev --port 18787 --host 127.0.0.1` |
| Kiểm thử | `npm test -- --run` |
| Kiểm tra mã nguồn | `npm run check` |

Nếu báo `access violation in the runtime`, thư viện Visual C++ trên máy đã cũ. Cài bản Microsoft Visual C++ Redistributable x64 mới nhất là hết.

Đưa lên Cloudflare lần đầu:

1. Đăng nhập: `npx cf auth login`.
2. Tạo khóa cho phần chuyển tiếp hình: `npx cf realtime turn keys create --name vview`. Lệnh này in ra `uid` và `secret`.
3. Ghi hai giá trị vào tệp `.env.secrets` trong thư mục `cloudflare`, không gửi tệp này cho ai:

   ```
   TURN_KEY_ID=uid ở bước 2
   TURN_KEY_API_TOKEN=secret ở bước 2
   ```

4. Mở `cloudflare.config.ts`, đổi `domains` thành địa chỉ của bạn. Tên miền phải nằm trong tài khoản Cloudflare đó.
5. Tài khoản chưa dùng Workers lần nào thì mở mục **Workers & Pages** trên trang Cloudflare một lần để có tên `workers.dev`. Cloudflare bắt buộc có tên này dù máy chủ không dùng tới.
6. Đưa lên: `npx cf deploy --secrets-file .env.secrets`. Những lần cập nhật sau chỉ cần lệnh này.
7. Trong app, bấm **Máy chủ** và nhập địa chỉ đó. Không cần gõ `https://`.

Hạn mức miễn phí theo tài liệu Cloudflare tháng 12/2026: 100.000 yêu cầu mỗi ngày và 1.000 GB chuyển tiếp mỗi tháng, sau đó 0,05 USD/GB.

### Bật đăng nhập bằng Google, Microsoft hoặc email

Mặc định máy chủ chưa yêu cầu đăng nhập và app không hiện phần này. Điền vào `SIGN_IN` trong `cloudflare/cloudflare.config.ts`, để trống mục không dùng, rồi đưa lên lại:

| Mục | Cần chuẩn bị |
|---|---|
| `googleClientID` | OAuth client loại **Desktop app** trên Google Cloud Console. Thêm dòng `GOOGLE_CLIENT_SECRET=...` vào `.env.secrets`, không ghi vào mã nguồn |
| `microsoftClientID` | Ứng dụng trên Microsoft Entra, cho tài khoản cá nhân (Hotmail, Live, Outlook), nền tảng **Mobile and desktop applications**, địa chỉ chuyển hướng `http://localhost`. Không cần khóa bí mật |
| `mailFrom` | Địa chỉ gửi mã, thuộc tên miền đã bật Email Sending. Gửi cho người bất kỳ cần gói Workers Paid, từ 5 USD/tháng (giá tháng 12/2026) |
| `required` | `true` để bắt buộc đăng nhập mới điều khiển được. Khi đó các bản trước 0.3.0 không điều khiển được máy khác nữa |

Thử tại chỗ bằng nhà cung cấp giả: `npx cf dev --mode signin`.

## Các lựa chọn

- **Mật khẩu:** mặc định là mật khẩu ngẫu nhiên, đổi mới khi mở lại app sau lần bấm **Thoát** (tắt máy hay app bị lỗi thì giữ nguyên). Bấm **Đặt mật khẩu mặc định** để dùng một mật khẩu cố định.
- **Chạy cùng Windows:** app tự chạy ở khay hệ thống sau khi đăng nhập Windows. Nếu chuyển `vview.exe` sang thư mục khác, mở app một lần để cập nhật đường dẫn.
- **Tự chạy lại khi lỗi:** app bị lỗi hoặc bị tắt đột ngột sẽ tự mở lại với ID và mật khẩu cũ.
- **Thoát hẳn:** bấm chuột phải vào biểu tượng ở khay, chọn **Thoát**. App hỏi lại, mặc định là **Không**. Ngắt hoặc đóng cửa sổ điều khiển cũng vậy. Nút X, nút thu nhỏ và **Thu xuống khay** chỉ cất cửa sổ, máy vẫn nhận kết nối.
- **Giới thiệu:** ở góc dưới cửa sổ chính và trong menu của biểu tượng ở khay.

Khi có người điều khiển, trên máy bị điều khiển:

- Cửa sổ chính tự thu xuống khay. Mở lại lúc nào cũng được.
- Ảnh nền desktop tạm ẩn để hình truyền nhẹ hơn, và tự hiện lại khi phiên kết thúc. Nếu máy bị tắt ngang giữa phiên thì ảnh nền hiện lại khi VView chạy lần sau.
- Biểu tượng ở khay có thêm chấm đỏ, rê chuột vào thì thấy ID đang điều khiển, và Windows hiện một thông báo ngắn. Nếu máy tắt thông báo của Windows thì chỉ còn chấm đỏ.
- Bấm chuột phải vào biểu tượng để chọn **Ngắt điều khiển từ xa** hoặc **Chat và gửi file**.

Windows có thể giấu biểu tượng sau mũi tên **^** ở khay. Kéo nó ra thanh tác vụ để luôn nhìn thấy.

## Giới hạn hiện tại

- Màn hình khóa và Ctrl+Alt+Del đã thử trên Windows 10 thật. Hộp thoại UAC và màn hình đăng nhập sau khi khởi động lại chưa thử trên máy thật.
- Máy không cài dịch vụ thì không điều khiển được các màn hình đó, và Windows cũng không cho VView điều khiển cửa sổ đang chạy quyền quản trị.
- Dịch vụ chỉ phục vụ tài khoản Windows đã cài nó và màn hình thật của máy, không phục vụ phiên Remote Desktop.
- Bản Linux mới chạy với X11, chưa có Wayland, chưa có bản cho máy ARM.
- App gồm hai tiến trình trông chừng nhau. Nếu cả hai bị tắt cùng một lúc thì phải mở lại bằng tay.
- Chưa có chữ ký số nên Windows SmartScreen có thể cảnh báo khi mở lần đầu. Chỉ chạy tệp lấy từ nguồn của bạn và đối chiếu với `SHA256SUMS.txt`.
- Nếu gõ tiếng Việt bị lặp dấu, tắt Unikey ở một trong hai máy.
- Máy cần có WebView2. Windows 11 có sẵn, Windows 10 thường đã có theo Microsoft Edge.

## Bảo mật

- Mật khẩu không gửi qua mạng và không ghi vào nhật ký. Hai máy dùng CPace để chứng minh cùng biết mật khẩu, máy chủ không đọc được hình ảnh và phím gõ.
- Nhập sai 5 lần thì tạm khóa kết nối.
- Mô tả đầy đủ, các điểm đã sửa và rủi ro còn lại: [docs/BAO-MAT.md](docs/BAO-MAT.md).
- Mật khẩu lưu trên máy Windows được mã hóa bằng DPAPI, chỉ tài khoản Windows đó mở được. Trên Linux chỉ có quyền tệp bảo vệ, yếu hơn.
- Thư viện CPace đang dùng (`filippo.io/cpace`) còn ở mức thử nghiệm và chưa được kiểm định độc lập. Nên thay hoặc kiểm định trước khi phát hành rộng rãi.

Cấu hình và nhật ký `vview.log` nằm trong `%LOCALAPPDATA%\VView`, trên Linux là `~/.local/share/VView`.

## Tự biên dịch

Cần Go 1.27 trở lên. Lệnh sau chạy toàn bộ kiểm thử rồi tạo lại thư mục `dist`:

```powershell
powershell -ExecutionPolicy Bypass -File .\build.ps1
```

Thêm `-Server vview.donggiagia.com` để đặt sẵn địa chỉ máy chủ trong bản phát hành, và `-Out dist\0.4.1` để xuất ra thư mục khác khi `dist\vview.exe` đang chạy. `tools/e2e` là công cụ thử app đang chạy từ bên ngoài.

Lệnh này tạo luôn bản Linux và tệp `.deb`, không cần máy Linux. Mỗi lần đẩy mã lên GitHub, bản Linux được cài và chạy thử trên Ubuntu 24.04 với desktop Xfce (`.github/workflows/linux.yml`).
