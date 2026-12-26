// Signing in: proving to the server which e-mail address the person at a
// device has. The address is then tied to the device's key, so nothing that
// could be stolen and used elsewhere is ever handed out.
import { encode } from "./protocol.ts";

export type Provider = "google" | "microsoft";

interface ProviderInfo {
	authorize: string;
	token: string;
	issuers: Array<string>;
	/** Where the provider may send the browser back: always this same PC. */
	redirect: RegExp;
}

const PROVIDERS: Record<Provider, ProviderInfo> = {
	google: {
		authorize: "https://accounts.google.com/o/oauth2/v2/auth",
		token: "https://oauth2.googleapis.com/token",
		issuers: ["https://accounts.google.com", "accounts.google.com"],
		redirect: /^http:\/\/127\.0\.0\.1:\d{2,5}$/,
	},
	microsoft: {
		// Personal accounts only (Hotmail, Live, Outlook). In a company's own
		// directory an administrator can write any address into an account.
		authorize: "https://login.microsoftonline.com/consumers/oauth2/v2.0/authorize",
		token: "https://login.microsoftonline.com/consumers/oauth2/v2.0/token",
		issuers: ["https://login.microsoftonline.com/9188040d-6c67-4c5b-b112-36a304b66dad/v2.0"],
		redirect: /^http:\/\/localhost:\d{2,5}$/,
	},
};

export function isProvider(s: string | undefined): s is Provider {
	return s === "google" || s === "microsoft";
}

/** What the server is set up for. */
export interface Accounts {
	client: Record<Provider, string>;
	googleSecret: string | undefined;
	mail: SendEmail | undefined;
	mailFrom: string;
	required: boolean;
}

export function methods(a: Accounts): Array<string> {
	return [
		...(a.client.google && a.googleSecret ? ["google"] : []),
		...(a.client.microsoft ? ["microsoft"] : []),
		...(a.mail && a.mailFrom ? ["email"] : []),
	];
}

/** The page to sign in on. The app adds where to come back to, and its secret. */
export function authorizeURL(a: Accounts, how: Provider, nonce: string): string {
	const u = new URL(PROVIDERS[how].authorize);
	u.search = new URLSearchParams({
		client_id: a.client[how],
		response_type: "code",
		scope: "openid email",
		prompt: "select_account",
		nonce,
	}).toString();
	return u.href;
}

/** Trades what the browser brought back for the address, or returns null. */
export async function redeem(
	a: Accounts,
	how: Provider,
	got: { code: string; verifier: string; redirect: string },
	nonce: string,
): Promise<string | null> {
	const p = PROVIDERS[how];
	if (!p.redirect.test(got.redirect)) {
		return null;
	}
	const body = new URLSearchParams({
		grant_type: "authorization_code",
		client_id: a.client[how],
		code: got.code,
		code_verifier: got.verifier,
		redirect_uri: got.redirect,
	});
	if (how === "google") {
		body.set("client_secret", a.googleSecret ?? "");
	}
	try {
		const r = await fetch(p.token, { method: "POST", body, signal: AbortSignal.timeout(8000) });
		if (!r.ok) {
			throw new Error(`status ${r.status}`);
		}
		const { id_token: token } = await r.json<{ id_token?: string }>();
		return addressIn(token, { issuers: p.issuers, client: a.client[how], nonce, how });
	} catch (error) {
		console.error(`sign-in with ${how}:`, error instanceof Error ? error.message : error);
		return null;
	}
}

/**
 * Reads the address from an ID token. It came straight from the provider over
 * TLS, which is what vouches for it; the claims say whom it was made for.
 */
function addressIn(
	token: string | undefined,
	want: { issuers: Array<string>; client: string; nonce: string; how: Provider },
): string | null {
	const part = token?.split(".")[1]?.replaceAll("-", "+").replaceAll("_", "/") ?? "";
	const bytes = Uint8Array.from(atob(part), (c) => c.charCodeAt(0));
	const c = claims(JSON.parse(new TextDecoder().decode(bytes)));
	const ok =
		want.issuers.includes(String(c.iss)) &&
		c.aud === want.client &&
		c.nonce === want.nonce &&
		typeof c.exp === "number" &&
		c.exp * 1000 > Date.now() - 60_000 &&
		(want.how !== "google" || c.email_verified === true);
	return ok ? parseEmail(c.email) : null;
}

interface Claims {
	iss?: unknown;
	aud?: unknown;
	nonce?: unknown;
	exp?: unknown;
	email?: unknown;
	email_verified?: unknown;
}

function claims(v: unknown): Claims {
	return typeof v === "object" && v !== null ? v : {};
}

/** Returns the address in the form it is stored and counted under. */
export function parseEmail(v: unknown): string | null {
	if (typeof v !== "string") {
		return null;
	}
	const s = v.trim().toLowerCase();
	return s.length <= 254 &&
		/^[a-z0-9!#$%&'*+/=?^_`{|}~-]+(\.[a-z0-9!#$%&'*+/=?^_`{|}~-]+)*@([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$/.test(
			s,
		)
		? s
		: null;
}

export function newCode(): string {
	const limit = Math.floor(2 ** 32 / 1_000_000) * 1_000_000;
	for (;;) {
		const [x = 0] = crypto.getRandomValues(new Uint32Array(1));
		if (x < limit) {
			return String(x % 1_000_000).padStart(6, "0");
		}
	}
}

/** What is stored in place of a code. */
export async function digest(...parts: Array<string>): Promise<string> {
	const data = new TextEncoder().encode(parts.join("|"));
	return encode(new Uint8Array(await crypto.subtle.digest("SHA-256", data)));
}

export async function mailCode(a: Accounts, to: string, code: string): Promise<boolean> {
	try {
		await a.mail?.send({
			from: { email: a.mailFrom, name: "VView" },
			to,
			subject: `${code} – VView`,
			text: [
				`Mã đăng nhập VView của bạn: ${code}`,
				"Mã dùng được trong 10 phút. Không đưa mã này cho ai, kể cả người tự xưng là nhân viên hỗ trợ.",
				"Nếu bạn không yêu cầu, hãy bỏ qua thư này.",
				"",
				`Your VView sign-in code: ${code}`,
				"It works for 10 minutes. Do not give it to anyone, not even someone who says they are support staff.",
				"If you did not ask for it, ignore this message.",
			].join("\n"),
		});
		return true;
	} catch (error) {
		// The error can name the recipient, so only its code is logged.
		const code = error instanceof Error && "code" in error ? String(error.code) : "unknown";
		console.error("sign-in mail:", code);
		return false;
	}
}
