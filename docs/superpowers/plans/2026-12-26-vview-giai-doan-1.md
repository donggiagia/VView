# VView giai đoạn 1 – Kế hoạch thực hiện

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Bản VView chạy được trên Windows: kết nối bằng ID/mật khẩu, xem và điều khiển màn hình, copy/paste văn bản, mật khẩu mặc định, tự chạy cùng Windows, tự mở lại khi lỗi.

**Architecture:** Một tệp `vview.exe` chạy nhiều vai trò: *supervisor* (giám sát) mở *core* (mạng, chụp màn hình, khay); mỗi cửa sổ là một tiến trình *window*/*viewer* riêng, giao diện HTML hiện bằng WebView2 và nói chuyện với Go qua 127.0.0.1 có mã bí mật. Hai máy tìm nhau qua `vview-server`, xác thực bằng PAKE, rồi truyền dữ liệu bằng WebRTC data channel.

**Tech Stack:** Go (CGO_ENABLED=0), pion/webrtc v4, pion/turn, coder/websocket, filippo.io/cpace, golang.org/x/{sys,crypto,text}, jchv/go-webview2, fyne.io/systray.

**Spec:** `docs/superpowers/specs/2026-12-26-vview-design.md`

## Global Constraints

- **Giai đoạn 1 chỉ làm cho Windows** (chủ dự án chốt ngày 2026-12-26), kể cả máy chủ trung gian khi chạy thử. Không viết, đóng gói hay thử bản Linux ở giai đoạn này.
- ID gồm 9 chữ số; mật khẩu ngẫu nhiên 8 ký tự, bỏ ký tự dễ nhầm (0/O, 1/l/I); mật khẩu mặc định tối thiểu 8 ký tự.
- Mỗi lúc chỉ một mật khẩu có hiệu lực. Mật khẩu ngẫu nhiên giữ nguyên khi lỗi hoặc khởi động lại máy, tạo mới sau khi bấm Thoát hoặc ↻.
- Mở lại sau 3 giây; quá 5 lỗi trong 1 phút thì giãn dần, tối đa 60 giây.
- Sai 5 lần từ một nguồn thì khóa 5 phút, các lần sau tăng dần; có giới hạn tổng mỗi phút trên mỗi máy.
- Không ghi mật khẩu, phím bấm, clipboard vào nhật ký. Mật khẩu không nằm trên dòng lệnh.
- Bảng "Đang được điều khiển từ xa" luôn hiện khi có phiên, không có tùy chọn ẩn.
- Giao diện tiếng Việt. Không dùng cgo. Tệp chạy dưới 30 MB. CPU khi chờ dưới 1%.
- Dữ liệu ở `%LOCALAPPDATA%\VView`, đổi được bằng biến `VVIEW_DATA_DIR` (dùng khi thử).
- Thư mục chưa phải kho git và chủ dự án chưa yêu cầu commit: thay bước commit bằng `go vet ./... && go test ./...` sạch.

## Review Focus

1. Mật khẩu mặc định có dấu tiếng Việt gõ bằng bộ gõ khác nhau (dựng sẵn/tổ hợp) → vẫn khớp. *(Task 2)*
2. ID nhập kèm khoảng trắng hoặc gạch nối → vẫn nhận. *(Task 1)*
3. Mất điện giữa lúc ghi cấu hình → không mất ID và mật khẩu. *(Task 2)*
4. Phiên rớt khi đang giữ phím/chuột → máy kia không bị kẹt phím. *(Task 6)*
5. Máy bị điều khiển đổi độ phân giải hoặc rút màn hình giữa phiên → hình vẫn đúng, không sập. *(Task 5)*

---

### Task 1: Gói tin và máy chủ trung gian

**Files:** Create `go.mod`, `internal/proto/proto.go`, `internal/server/{server,store,limit,turn}.go`, `cmd/vview-server/main.go`; Test `internal/proto/proto_test.go`, `internal/server/server_test.go`

**Produces:**
- `proto.Msg{Type, Role, Pub, Nonce, Sig, ID, Target, SID, From, Src, Data, Err string/[]byte; ICE []proto.ICE}` gửi dạng JSON qua WebSocket `/ws`
- `proto.ParseID(string) (string, error)`, `proto.FormatID(string) string`
- `server.New(server.Options{DataFile, TurnAddr, PublicIP string}) (*Server, error)`, `(*Server).Handler() http.Handler`, `Close()`

Bắt tay: `hello{role,pub}` → `challenge{nonce}` → `auth{sig}` → `welcome{id}`. Chữ ký Ed25519 trên `"vview-auth-v1"||nonce`. Viewer gửi `connect{target}`; host nhận `incoming{sid,from,src}`; hai bên trao đổi `relay{sid,data}`; `close{sid}`. Host gửi `turn{sid}` để nhận mã TURN ngắn hạn (HMAC, 10 phút để bắt đầu).

- [ ] Test: `TestParseID` ("123 456 789", "123-456-789" → "123456789"; "12345678", "abc" → lỗi)
- [ ] Test: `TestSameKeyKeepsID` (khởi động lại máy chủ, cùng khóa → cùng ID), `TestBadSignatureRejected`, `TestRelayBetweenPeers`, `TestConnectOffline` (Err = "offline"), `TestConnectRateLimit`, `TestViewerCannotRequestTurn`, `TestStrangerCannotInjectIntoSession`
- [ ] Viết mã, chạy `go test ./internal/proto ./internal/server` → PASS

### Task 2: Mật khẩu và lưu trữ

**Files:** Create `internal/secret/{password,store,protect_windows}.go`; Test `internal/secret/secret_test.go`

**Produces:** `secret.RandomPassword() string`; `secret.Normalize(string) string` (NFC, bỏ khoảng trắng hai đầu); `secret.Open(dir) (*Store, error)`; `(*Store)`: `Key() ed25519.PrivateKey`, `ID/SetID`, `Password() (pw string, isDefault bool)`, `SetDefault(pw) error`, `ClearDefault()`, `Regenerate()`, `MarkCleanExit()`, `OnStart()`, `Settings()/SetSettings(Settings{RestartOnCrash bool, Server string})`, `Peer(id)/RememberPeer(id,pw)/ForgetPeer(id)`

- [ ] Test: `TestPasswordKeptAfterCrash`, `TestRandomPasswordChangesAfterCleanExit`, `TestDefaultKeptAfterCleanExit`, `TestDefaultMinLength` (7 → lỗi, 8 → được), `TestUnicodeForms`, `TestCorruptFileFallsBackToBackup`, `TestNoPlaintextOnDisk`
- [ ] Viết mã: ghi tệp tạm, fsync, đổi tên, giữ `.bak`; bảo vệ bằng DPAPI. Chạy test → PASS

### Task 3: Bắt tay bằng mật khẩu

**Files:** Create `internal/pake/pake.go`, `internal/session/lockout.go`; Test cùng thư mục

**Produces:** `pake.Start(pw, viewerID, hostID) (*Viewer, msgA)`, `(*Viewer).Finish(msgB) (confirmA, *Keys, error)`, `pake.Respond(pw, viewerID, hostID, msgA) (msgB, *HostState, error)`, `(*HostState).Verify(confirmA) (confirmB, *Keys, error)`, `(*Keys).CheckHost(confirmB) error`, `(*Keys).Seal/Open([]byte)`; `session.NewLockout(now func() time.Time)`, `.Allow(src) (ok bool, wait time.Duration)`, `.Fail(src)`, `.Success(src)`

Host tính một lần thử ngay khi trả `msgB`, nên bỏ ngang cũng bị tính là sai.

- [ ] Test: `TestHandshakeOK`, `TestWrongPassword`, `TestDifferentIDsFail`, `TestSealTamperAndReplay`, `TestLockAfterFive`, `TestLockGrows` (5, 10, 20 phút, tối đa 60), `TestGlobalLimit` (30 lần/phút), `TestSuccessResets`
- [ ] Viết mã → PASS

### Task 4: Kết nối đầu cuối

**Files:** Create `internal/relay/client.go`, `internal/session/{wire,host,viewer}.go`; Test `internal/session/session_test.go`

**Produces:** `relay.Dial(ctx, url, key, role) (*relay.Client, error)`; `session.HostOptions{Password func() string; NewScreen func() (screen.Source, error); Input input.Sink; Clip clip.Board; OnChange func([]Active)}`; `session.RunHost(ctx, client, opts)`; `session.Connect(ctx, client, target, pw) (*Viewer, error)`; lỗi `ErrWrongPassword`, `ErrLocked`, `ErrOffline`, `ErrBusy`

SDP và mã TURN chỉ gửi sau khi hai bên xác nhận mật khẩu, và luôn được mã hóa bằng `Keys`. Hai kênh: `ctl` (JSON) và `video` (gói tối đa 32 KB, ghép lại ở bên nhận).

- [ ] Test qua máy chủ thật trên localhost: `TestConnectAndReceiveFrame`, `TestWrongPasswordError`, `TestLockedAfterFive`, `TestSecondViewerBusy`, `TestHostDisconnect`, `TestPasswordNeverOnWire` (ghi lại mọi gói qua máy chủ, không chứa mật khẩu hay SDP)
- [ ] Viết mã → PASS

### Task 5: Hình ảnh

**Files:** Create `internal/screen/{source,tiles,fake,gdi_windows}.go`; Test `internal/screen/tiles_test.go`, `gdi_windows_test.go`

**Produces:** `screen.Source{Monitors() []Monitor; Select(i int); Grab() (*image.RGBA, error); Cursor() string; Close()}`; `screen.NewEncoder() *Encoder`, `(*Encoder).Encode(img, quality int, full bool) (Frame, bool)`; `screen.Frame{W,H int; Rects []Rect}`, `Frame.Marshal() []byte`, `ParseFrame`, `Apply(dst *image.RGBA, f Frame)`

Ô 64×64, so với hình trước, gộp ô thay đổi liền nhau theo hàng, nén JPEG song song. Tối đa 2 khung chưa được xác nhận. Hình đứng yên 400 ms thì gửi lại vùng đó ở chất lượng cao.

- [ ] Test: `TestUnchangedSendsNothing`, `TestOnlyChangedTiles`, `TestResizeSendsFull`, `TestRoundTrip` (sai lệch trung bình nhỏ), `TestMalformedFrame`, `BenchmarkFullFrame1440x900`, `TestGDIGrab`
- [ ] Viết mã → PASS

### Task 6: Chuột, bàn phím, clipboard

**Files:** Create `internal/input/{input,keymap,sendinput_windows}.go`, `internal/clip/{clip,clip_windows}.go`; Test `internal/input/input_test.go`

**Produces:** `input.Event{T string; X,Y float64; B int; DX,DY int; Code string; Down bool}` (X, Y từ 0 tới 1 trên màn hình đang xem); `input.Sink{Apply(Event, screen.Monitor) error}`; `input.NewTracker(Sink)` với `Apply` và `ReleaseAll()`; `clip.Board{Get() (string, error); Set(string) error; Seq() uint32}`

- [ ] Test: `TestReleaseAllOnDisconnect`, `TestUnknownKeyIgnored`, `TestKeymapCoversKeyboard`, `TestCoordsClamped`, `TestSendInputHarmless` (F24, chuột về lại chỗ cũ)
- [ ] Viết mã. Clipboard tối đa 1 MB, không dội lại nội dung vừa nhận → PASS

### Task 7: Tự mở lại và tự chạy

**Files:** Create `internal/supervise/supervise.go`, `internal/autostart/autostart_windows.go`; Test `internal/supervise/supervise_test.go`

**Produces:** `supervise.Backoff{}` với `Next(now time.Time) time.Duration`; `supervise.Run(ctx, start func() (*exec.Cmd, error), enabled func() bool) error`; `supervise.ExitClean = 0`; `autostart.Enabled() bool`, `autostart.Set(bool) error`

Core cũng theo dõi supervisor và mở lại nó nếu bị tắt, nên tắt tiến trình nào cũng hồi phục.

- [ ] Test: `TestBackoff` (3 giây cho 5 lần đầu, rồi 6, 12, 24, 48, 60, 60; yên ổn 1 phút thì về 3), `TestCleanExitStops`, `TestCrashRestarts`
- [ ] Viết mã → PASS

### Task 8: Giao diện và ghép nối

**Files:** Create `internal/ui/{server,window_windows,banner_windows}.go`, `internal/ui/web/{main,viewer}.html`, `internal/core/core.go`, `cmd/vview/main.go`; Test `internal/ui/server_test.go`

**Consumes:** mọi phần trên. **Produces:** `vview.exe`; API nội bộ `/api/state`, `/api/password`, `/api/settings`, `/api/connect`, `/ws/view`

- [ ] Test: `TestRejectsWithoutToken`, `TestRejectsForeignHost`, `TestSetDefaultPasswordValidation`
- [ ] Cửa sổ chính theo bản phác ở mục 3 của bản thiết kế; nút X thu xuống khay; menu khay có Mở và Thoát; chạy lần hai thì hiện cửa sổ đang có
- [ ] Cửa sổ điều khiển: chọn màn hình, vừa khung/kích thước thật, Ngắt, tự nối lại trong 30 giây
- [ ] Bảng báo đang bị điều khiển kèm nút Ngắt
- [ ] Menu Giới thiệu ở cửa sổ chính và khay, nội dung lấy từ `internal/about` (`TestCopyrightText` so nguyên văn với bản thiết kế)

### Task 9: Kiểm tra toàn bộ và đóng gói

**Files:** Create `build.ps1`, `README.md`

- [ ] `build.ps1` chạy test, tạo `dist/vview.exe`, `dist/vview-server.exe`, `dist/SHA256SUMS.txt`
- [ ] Chạy thật hai bản với hai thư mục dữ liệu: kết nối, sai mật khẩu, tắt đột ngột từng tiến trình rồi đo thời gian hồi phục (≤ 10 giây, cùng ID và mật khẩu), Thoát thì không kết nối được
- [ ] Đo khung hình/giây ở 1440×900, CPU khi chờ, dung lượng tệp
- [ ] README tiếng Việt: cách dùng, giới hạn của giai đoạn 1, cảnh báo SmartScreen
