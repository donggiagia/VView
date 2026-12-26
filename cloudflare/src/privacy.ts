// What Google and Microsoft ask every app that offers their sign-in to publish.
const PAGE = `<!doctype html>
<html lang="vi"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width"><title>VView – Quyền riêng tư</title>
<style>body{font:16px/1.6 "Segoe UI",sans-serif;max-width:42rem;margin:2rem auto;padding:0 1rem;color:#10242e}h1{font-size:1.5rem}h2{font-size:1.15rem;margin-top:2rem}</style></head><body>
<h1>VView – Quyền riêng tư</h1>
<p>Khi bạn đăng nhập VView, máy chủ nhận và lưu <b>địa chỉ email</b> của bạn cùng số ID của máy đang dùng. VView không nhận mật khẩu tài khoản, danh bạ, thư hay file của bạn.</p>
<p>Email được dùng để biết ai điều khiển máy khác và hiện cho người ở máy bị điều khiển. Email không được bán hay dùng để quảng cáo.</p>
<p>Máy chủ giữ địa chỉ mạng trong tối đa một giờ để chặn việc dò mật khẩu và gửi thư rác. Hình ảnh, phím bấm, chat và file đi giữa hai máy dưới dạng mã hóa, máy chủ không đọc được.</p>
<p>Bấm <b>Đăng xuất</b> trong VView để xóa email khỏi máy chủ. Liên hệ: donggiagia68@gmail.com</p>
<h2 lang="en">Privacy (English)</h2>
<div lang="en"><p>When you sign in to VView, the server receives and keeps your <b>e-mail address</b> with the ID of the computer you use. VView never receives your account password, contacts, mail or files.</p>
<p>The address shows who is controlling another computer, including to the person at that computer. It is not sold or used for advertising.</p>
<p>Network addresses are kept for up to one hour to stop password guessing and spam. Pictures, keystrokes, chat and files travel encrypted between the two computers and the server cannot read them.</p>
<p>Choose <b>Sign out</b> in VView to delete your address from the server. Contact: donggiagia68@gmail.com</p></div>
</body></html>`;

export function privacy(): Response {
	return new Response(PAGE, {
		headers: {
			"Content-Type": "text/html; charset=utf-8",
			"Content-Security-Policy":
				"default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'none'",
			"X-Content-Type-Options": "nosniff",
		},
	});
}
