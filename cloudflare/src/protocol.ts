// The messages of internal/proto/proto.go. Byte fields are standard base64.

export interface ICE {
	urls: Array<string>;
	user?: string;
	pass?: string;
}

export interface Msg {
	t: string;
	role?: string;
	pub?: string;
	nonce?: string;
	sig?: string;
	id?: string;
	target?: string;
	sid?: string;
	from?: string;
	src?: string;
	data?: string;
	err?: string;
	ice?: Array<ICE>;
	/** Like sig, but over the server's name too, so it is worthless elsewhere. */
	sig2?: string;
	/** Ways to sign in: google, microsoft, email. */
	how?: string;
	methods?: Array<string>;
	/** Controlling other machines takes signing in first. */
	need?: boolean;
	email?: string;
	url?: string;
	code?: string;
	verifier?: string;
	redirect?: string;
	/** What a phone listens for: names of machines that only their owners can tell. */
	topic?: string;
	/** All of a phone's, separated by spaces. */
	topics?: string;
}

export type Role = "host" | "viewer";

export const MAX_MESSAGE = 64 << 10;

const TEXT_FIELDS = [
	"role",
	"pub",
	"sig",
	"target",
	"sid",
	"data",
	"err",
	"sig2",
	"how",
	"email",
	"code",
	"verifier",
	"redirect",
	"topic",
	"topics",
] as const;

/** Reads a client's message, or returns null if it is not one. */
export function parse(raw: string | ArrayBuffer): Msg | null {
	if (typeof raw !== "string") {
		return null;
	}
	let m: unknown;
	try {
		m = JSON.parse(raw);
	} catch {
		return null;
	}
	if (typeof m !== "object" || m === null) {
		return null;
	}
	const fields: Record<string, unknown> = { ...m };
	if (typeof fields["t"] !== "string") {
		return null;
	}
	const msg: Msg = { t: fields["t"] };
	for (const f of TEXT_FIELDS) {
		const v = fields[f];
		if (typeof v === "string") {
			msg[f] = v;
		} else if (v !== undefined) {
			return null;
		}
	}
	return msg;
}

/** Accepts an ID as people type it: nine digits with separators. */
export function parseID(s: string | undefined): string | null {
	const digits = (s ?? "").replaceAll(/[\s.-]/g, "");
	return /^\d{9}$/.test(digits) ? digits : null;
}

const TOPIC = /^[\w-]{22}$/;
const MAX_TOPICS = 64;

/** Whether s looks like what wake.Topic of internal/wake returns. */
export function isTopic(s: string | undefined): s is string {
	return TOPIC.test(s ?? "");
}

/** Takes a phone's list apart, or returns null if it is not one. */
export function parseTopics(s: string | undefined): Array<string> | null {
	const list = (s ?? "").split(" ");
	return list.length <= MAX_TOPICS && list.every((t) => isTopic(t)) ? list : null;
}

export function encode(b: Uint8Array): string {
	return btoa(String.fromCharCode(...b));
}

export function decode(s: string | undefined): Uint8Array<ArrayBuffer> | null {
	try {
		return Uint8Array.from(atob(s ?? ""), (c) => c.charCodeAt(0));
	} catch {
		return null;
	}
}

/** Checks that a client owns the device key it claims. */
export async function verifyAuth(
	pub: Uint8Array<ArrayBuffer>,
	nonce: Uint8Array<ArrayBuffer>,
	sig: Uint8Array<ArrayBuffer>,
	role: Role,
	server?: string,
): Promise<boolean> {
	const context = new TextEncoder().encode(
		server === undefined ? `vview-auth-v1|${role}|` : `vview-auth-v2|${role}|${server}|`,
	);
	const signed = new Uint8Array(context.length + nonce.length);
	signed.set(context);
	signed.set(nonce, context.length);
	try {
		const key = await crypto.subtle.importKey("raw", pub, "Ed25519", false, ["verify"]);
		return await crypto.subtle.verify("Ed25519", key, sig, signed);
	} catch {
		return false; // not a valid key
	}
}
