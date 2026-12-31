import { env, exports } from "cloudflare:workers";
import { evictDurableObject, runInDurableObject } from "cloudflare:test";
import { afterEach, beforeEach, expect, it, vi } from "vite-plus/test";

import type { Msg, Role } from "../src/protocol.ts";
import { encode } from "../src/protocol.ts";
import { sourceKey } from "../src/source.ts";

let address = 0;
let src = "";
beforeEach(() => {
	src = `198.51.100.${++address}`; // each test has its own limits
});
afterEach(() => vi.unstubAllGlobals());

const hub = () => exports.Hub.getByName("hub");

/** One client of the server, reading its messages in order. */
class Peer {
	id = "";
	closed: number | null = null;
	private readonly queue: Array<Msg> = [];
	private wake: (() => void) | null = null;

	constructor(readonly ws: WebSocket) {
		ws.accept();
		ws.addEventListener("message", (e) => {
			this.queue.push(JSON.parse(String(e.data)));
			this.wake?.();
		});
		ws.addEventListener("close", (e) => {
			this.closed = e.code;
			this.wake?.();
		});
	}

	send(m: Msg): void {
		this.ws.send(JSON.stringify(m));
	}

	async recv(): Promise<Msg> {
		for (let i = 0; i < 100 && this.queue.length === 0; i++) {
			await new Promise<void>((done) => {
				this.wake = done;
				setTimeout(done, 30);
			});
		}
		const m = this.queue.shift();
		if (!m) throw new Error(`no message (closed: ${this.closed})`);
		return m;
	}

	async silent(): Promise<void> {
		await new Promise((done) => setTimeout(done, 200));
		expect(this.queue).toEqual([]);
	}
}

async function dial(headers: Record<string, string> = {}): Promise<Response> {
	return exports.default.fetch("https://vview.example/ws", {
		headers: { Upgrade: "websocket", "CF-Connecting-IP": src, ...headers },
	});
}

const newKey = async () =>
	(await crypto.subtle.generateKey("Ed25519", true, ["sign", "verify"])) as CryptoKeyPair;

async function raw(role: Role, signer: CryptoKeyPair, claimed = signer): Promise<[Peer, Msg]> {
	const { webSocket } = await dial();
	const p = new Peer(webSocket!);
	const pub = (await crypto.subtle.exportKey("raw", claimed.publicKey)) as ArrayBuffer;
	p.send({ t: "hello", role, pub: encode(new Uint8Array(pub)) });
	const { nonce = "" } = await p.recv();
	const signed = Uint8Array.from([
		...new TextEncoder().encode(`vview-auth-v1|${role}|`),
		...Uint8Array.from(atob(nonce), (c) => c.charCodeAt(0)),
	]);
	const sig = await crypto.subtle.sign("Ed25519", signer.privateKey, signed);
	p.send({ t: "auth", sig: encode(new Uint8Array(sig)) });
	return [p, await p.recv()];
}

async function join(role: Role, key?: CryptoKeyPair): Promise<Peer> {
	const [p, m] = await raw(role, key ?? (await newKey()));
	expect(m).toMatchObject({ t: "welcome", ice: [{ urls: ["stun:stun.cloudflare.com:3478"] }] });
	p.id = m.id!;
	return p;
}

async function pair(): Promise<{ h: Peer; v: Peer; sid: string }> {
	const [h, v] = [await join("host"), await join("viewer")];
	v.send({ t: "connect", target: h.id });
	const c = await v.recv();
	expect(c).toMatchObject({ t: "connected", target: h.id });
	expect(await h.recv()).toEqual({ t: "incoming", sid: c.sid, from: v.id, src });
	return { h, v, sid: c.sid! };
}

it("answers health checks and refuses everything that is not the app", async () => {
	const get = (path: string) => exports.default.fetch(`https://vview.example${path}`);
	expect(await (await get("/healthz")).text()).toBe("ok");
	expect((await get("/ws")).status).toBe(426);
	expect((await get("/")).status).toBe(404);
	expect((await dial({ Origin: "https://evil.example" })).status).toBe(403);
	expect((await dial({ Origin: "null" })).status).toBe(403);
});

it("gives a device the same ID every time, even after being unloaded", async () => {
	const key = await newKey();
	const { id } = await join("host", key);
	expect(id).toMatch(/^[1-9]\d{8}$/);
	expect((await join("host")).id).not.toBe(id);
	await evictDurableObject(hub());
	expect((await join("host", key)).id).toBe(id);
});

it("rejects a device that does not own its key", async () => {
	const [p, m] = await raw("host", await newKey(), await newKey());
	expect(m).toEqual({ t: "error", err: "auth" });
	await vi.waitFor(() => expect(p.closed).toBe(1008));
});

it("keeps machines online and calls open while unloaded", async () => {
	const { h, v, sid } = await pair();
	await evictDurableObject(hub());
	v.send({ t: "relay", sid, data: "YQ==" });
	expect(await h.recv()).toEqual({ t: "relay", sid, data: "YQ==" });
	await evictDurableObject(hub());
	h.send({ t: "relay", sid, data: "Yg==" });
	expect(await v.recv()).toEqual({ t: "relay", sid, data: "Yg==" });
	const w = await join("viewer");
	await evictDurableObject(hub());
	w.send({ t: "connect", target: h.id });
	expect((await w.recv()).t).toBe("connected");
});

it.each(["host", "viewer"])(
	"tells the other side when the %s vanishes while unloaded",
	async (who) => {
		const { h, v, sid } = await pair();
		await evictDurableObject(hub());
		const [gone, left] = who === "host" ? [h, v] : [v, h];
		gone.ws.close(1000, "bye");
		expect(await left.recv()).toEqual({ t: "close", sid });
		if (who === "host") {
			v.send({ t: "connect", target: h.id });
			expect(await v.recv()).toMatchObject({ t: "error", err: "offline" });
		}
	},
);

it("ends a call once when one side hangs up", async () => {
	const { h, v, sid } = await pair();
	h.send({ t: "close", sid });
	expect(await v.recv()).toEqual({ t: "close", sid });
	v.send({ t: "relay", sid, data: "YQ==" });
	await h.silent();
	await v.silent();
});

it("does not let a stranger touch a call", async () => {
	const { h, v, sid } = await pair();
	const x = await join("viewer");
	for (const t of ["relay", "close", "turn"]) x.send({ t, sid, data: "ZXZpbA==" });
	await h.silent();
	await v.silent();
	await x.silent();
});

it("replaces the stale connection when a machine comes back", async () => {
	const key = await newKey();
	const old = await join("host", key);
	const now = await join("host", key);
	await vi.waitFor(() => expect(old.closed).toBe(1000));
	const v = await join("viewer");
	v.send({ t: "connect", target: now.id });
	expect((await v.recv()).t).toBe("connected");
	expect((await now.recv()).t).toBe("incoming");
});

it("limits how often one address may try to connect", async () => {
	const v = await join("viewer");
	const codes: Array<string | undefined> = [];
	for (let i = 0; i < 21; i++) {
		v.send({ t: "connect", target: "000 000 000" });
		codes.push((await v.recv()).err);
	}
	expect(codes.slice(0, 20)).toEqual(Array(20).fill("offline"));
	expect(codes[20]).toBe("rate");
});

it("limits new IDs per address without locking out known machines", async () => {
	const key = await newKey();
	const { id } = await join("host", key);
	await runInDurableObject(hub(), (_, state) =>
		state.storage.sql.exec(
			"UPDATE quota SET n = ? WHERE key = ?",
			env.NEW_IDS_PER_HOUR,
			`id|${src}`,
		),
	);
	await evictDurableObject(hub());
	const [, m] = await raw("host", await newKey());
	expect(m).toEqual({ t: "error", err: "rate" });
	expect((await join("host", key)).id).toBe(id);
});

it.each([
	["not JSON", "nonsense", 1007],
	["the wrong shape", '{"t":"hello","role":{}}', 1007],
	["too big", JSON.stringify({ t: "hello", data: "x".repeat(65536) }), 1009],
	["out of order", '{"t":"connect","target":"123456789"}', 1008],
])("hangs up on a message that is %s", async (_, text, code) => {
	const p = new Peer((await dial()).webSocket!);
	p.ws.send(text);
	await vi.waitFor(() => expect(p.closed).toBe(code));
});

it("hands relay access to the host only, and never the key itself", async () => {
	const { h, v, sid } = await pair();
	h.send({ t: "turn", sid });
	expect((await h.recv()).ice).toHaveLength(1); // no key configured: STUN alone

	const calls: Array<{ url: string; auth: string | null; body: unknown }> = [];
	const user = { username: "u", credential: "p" };
	await runInDurableObject(hub(), (instance) => {
		Object.assign((instance as unknown as { env: object }).env, {
			TURN_KEY_ID: "kid",
			TURN_KEY_API_TOKEN: "top-secret",
		});
	});
	vi.stubGlobal("fetch", async (url: string, init: RequestInit) => {
		calls.push({
			url,
			auth: new Headers(init.headers).get("Authorization"),
			body: JSON.parse(String(init.body)),
		});
		const at = "turn.cloudflare.com";
		return Response.json(
			{
				iceServers: [
					{ urls: ["stun:stun.cloudflare.com:3478", "stun:stun.cloudflare.com:443"] },
					{
						urls: [
							`turn:${at}:3478?transport=udp`,
							`turn:${at}:3478?transport=tcp`,
							`turns:${at}:5349?transport=tcp`,
							`turn:${at}:80?transport=tcp`,
							`turns:${at}:443?transport=tcp`,
						],
						...user,
					},
				],
			},
			{ status: 201 },
		);
	});
	h.send({ t: "turn", sid });
	const reply = await h.recv();
	expect(reply.ice?.[1]).toEqual({
		urls: [
			"turn:turn.cloudflare.com:3478?transport=udp",
			"turns:turn.cloudflare.com:443?transport=tcp",
		],
		user: "u",
		pass: "p",
	});
	expect(JSON.stringify(reply)).not.toContain("top-secret");
	expect(calls).toEqual([
		{
			url: "https://rtc.live.cloudflare.com/v1/turn/keys/kid/credentials/generate-ice-servers",
			auth: "Bearer top-secret",
			body: { ttl: 43200, customIdentifier: h.id },
		},
	]);
	v.send({ t: "turn", sid });
	await v.silent();

	vi.stubGlobal("fetch", async () => new Response("no", { status: 500 }));
	h.send({ t: "turn", sid });
	expect((await h.recv()).ice).toHaveLength(1); // the call goes on without a relay
});

it("counts a whole IPv6 network as one source", () => {
	expect(sourceKey("203.0.113.7")).toBe("203.0.113.7");
	expect(sourceKey("::ffff:203.0.113.7")).toBe("203.0.113.7");
	expect(sourceKey("2001:db8:1:2:3:4:5:6")).toBe("2001:db8:1:2::/64");
	expect(sourceKey("2001:0DB8:1:2::9")).toBe("2001:db8:1:2::/64");
	expect(sourceKey("2001:db8::1")).toBe("2001:db8:0:0::/64");
	expect(sourceKey(null)).toBe("unknown");
});

// Signing in

const HOST = "vview.example";

const [topicA, topicB] = ["AAAAAAAAAAAAAAAAAAAAAA", "BBBBBBBBBBBBBBBBBBBBB-"];

async function phone(topics: string): Promise<Peer> {
	const p = new Peer((await dial()).webSocket!);
	p.send({ t: "watch", topics });
	return p;
}

it("passes calls on to the phone that waits for them, even after being unloaded", async () => {
	const v = await join("viewer");
	const ring = (topic: string) => v.send({ t: "wake", topic, data: "Y2FsbA==" });
	ring(topicB);
	expect(await v.recv()).toEqual({ t: "error", err: "nophone" });
	const [p, other] = [await phone(`${topicA} ${topicB}`), await phone(topicA)];
	await p.silent();
	await evictDurableObject(hub());
	ring(topicB);
	expect(await v.recv()).toEqual({ t: "ringing" });
	const m = await p.recv();
	expect(m).toEqual({ t: "wake", sid: m.sid, topic: topicB, data: "Y2FsbA==" });
	await evictDurableObject(hub());
	p.send({ t: "woke", sid: m.sid });
	expect(await v.recv()).toEqual({ t: "woke" });
	p.send({ t: "woke", sid: m.sid, err: "clock" });
	expect(await v.recv()).toEqual({ t: "woke", err: "clock" });
	await other.silent();
	p.ws.close();
	await vi.waitFor(async () => {
		ring(topicB);
		expect(await v.recv()).toEqual({ t: "error", err: "nophone" });
	});
});

it("lets phones do nothing else, and nobody but viewers call them", async () => {
	const p = await phone(topicA);
	p.send({ t: "connect", target: "123456789" });
	expect(await p.recv()).toEqual({ t: "error", err: "bad" });
	for (const topics of ["", "short", Array(65).fill(topicA).join(" ")]) {
		expect(await (await phone(topics)).recv()).toEqual({ t: "error", err: "bad" });
	}
	const h = await join("host");
	h.send({ t: "wake", topic: topicA });
	expect(await h.recv()).toEqual({ t: "error", err: "bad" });
	const v = await join("viewer");
	v.send({ t: "wake", topic: topicA, data: "A".repeat(500) });
	expect(await v.recv()).toEqual({ t: "error", err: "bad" });
});

async function person(key: CryptoKeyPair, server = HOST): Promise<[Peer, Msg]> {
	const p = new Peer((await dial()).webSocket!);
	const pub = (await crypto.subtle.exportKey("raw", key.publicKey)) as ArrayBuffer;
	p.send({ t: "hello", role: "viewer", pub: encode(new Uint8Array(pub)) });
	const { nonce = "" } = await p.recv();
	const sign = async (context: string) =>
		encode(
			new Uint8Array(
				await crypto.subtle.sign(
					"Ed25519",
					key.privateKey,
					Uint8Array.from([
						...new TextEncoder().encode(context),
						...Uint8Array.from(atob(nonce), (c) => c.charCodeAt(0)),
					]),
				),
			),
		);
	p.send({
		t: "auth",
		sig: await sign("vview-auth-v1|viewer|"),
		sig2: await sign(`vview-auth-v2|viewer|${server}|`),
	});
	const m = await p.recv();
	p.id = m.id ?? "";
	return [p, m];
}

const mails: Array<{ to: string; subject: string; text: string }> = [];
async function setUp(over: object = {}): Promise<void> {
	mails.length = 0;
	await runInDurableObject(hub(), (instance) => {
		Object.assign((instance as unknown as { env: object }).env, {
			GOOGLE_CLIENT_ID: "g-client",
			GOOGLE_CLIENT_SECRET: "g-secret",
			MICROSOFT_CLIENT_ID: "m-client",
			MAIL: { send: async (m: (typeof mails)[0]) => void mails.push(m) },
			MAIL_FROM: "vview@example.com",
			SIGN_IN_REQUIRED: "yes",
			...over,
		});
	});
}
const lastCode = () => /^\d{6}/.exec(mails.at(-1)!.subject)![0];
let people = 0;
const mailbox = () => `person${++people}@example.com`;

it("offers no sign-in and asks for none until it is set up", async () => {
	const [, m] = await person(await newKey());
	expect(m).not.toHaveProperty("methods");
	await pair();
});

it("lets nobody control a machine before signing in, then says who it is", async () => {
	await setUp();
	const h = await join("host");
	const key = await newKey();
	const [p, welcome] = await person(key);
	expect(welcome).toMatchObject({ methods: ["google", "microsoft", "email"], need: true });
	p.send({ t: "connect", target: h.id });
	expect(await p.recv()).toMatchObject({ t: "error", err: "signin" });

	const email = mailbox();
	p.send({ t: "signin", how: "email", email: ` ${email.toUpperCase()} ` });
	expect(await p.recv()).toEqual({ t: "signin", how: "email", email });
	expect(mails[0]).toMatchObject({ to: email });
	p.send({ t: "code", how: "email", code: lastCode() });
	expect(await p.recv()).toEqual({ t: "signed", email });
	p.send({ t: "connect", target: h.id });
	expect((await p.recv()).t).toBe("connected");
	expect(await h.recv()).toMatchObject({ t: "incoming", from: p.id, email });

	// The device stays signed in, but another cannot claim that, and neither
	// can a server that passes on an answer meant for itself.
	const [again, back] = await person(key);
	expect(back.email).toBe(email);
	expect((await person(await newKey()))[1]).not.toHaveProperty("email");
	const [fooled, m] = await person(key, "evil.example");
	expect(m).not.toHaveProperty("email");
	fooled.send({ t: "connect", target: h.id });
	expect(await fooled.recv()).toMatchObject({ err: "signin" });

	again.send({ t: "signout" });
	expect(await again.recv()).toEqual({ t: "signed", email: "" });
	again.send({ t: "connect", target: h.id });
	expect(await again.recv()).toMatchObject({ err: "signin" });
	await setUp({ SIGN_IN_REQUIRED: "no" });
	again.send({ t: "connect", target: h.id });
	expect((await again.recv()).t).toBe("connected");
});

it("allows five guesses at a mailed code", async () => {
	await setUp();
	const [p] = await person(await newKey());
	p.send({ t: "signin", how: "email", email: mailbox() });
	await p.recv();
	const right = lastCode();
	for (let i = 0; i < 5; i++) {
		p.send({ t: "code", how: "email", code: right === "000000" ? "000001" : "000000" });
		expect(await p.recv()).toEqual({ t: "error", err: "code" });
	}
	p.send({ t: "code", how: "email", code: right });
	expect(await p.recv()).toEqual({ t: "error", err: "code" });
});

it("forgets a mailed code after ten minutes and after one use", async () => {
	await setUp();
	const key = await newKey();
	const [p] = await person(key);
	p.send({ t: "signin", how: "email", email: mailbox() });
	await p.recv();
	await runInDurableObject(hub(), (_, state) =>
		state.storage.sql.exec("UPDATE codes SET until = ? WHERE id = ?", Date.now() - 1, p.id),
	);
	p.send({ t: "code", how: "email", code: lastCode() });
	expect(await p.recv()).toMatchObject({ err: "code" });
	p.send({ t: "signin", how: "email", email: mailbox() });
	await p.recv();
	for (const want of ["signed", "error"]) {
		p.send({ t: "code", how: "email", code: lastCode() });
		expect((await p.recv()).t).toBe(want);
	}
});

it("does not let anyone flood a mailbox", async () => {
	await setUp();
	const email = mailbox();
	const answers: Array<string | undefined> = [];
	for (let i = 0; i < 4; i++) {
		src = `203.0.113.${i + 1}`;
		const [p] = await person(await newKey());
		p.send({ t: "signin", how: "email", email });
		answers.push((await p.recv()).err);
	}
	expect(answers).toEqual([undefined, undefined, undefined, "codes"]);
	expect(mails).toHaveLength(3);
	const [p] = await person(await newKey());
	for (const bad of ["x", "a@b", "a b@example.com", "a@example.com\nBcc: b@example.com", ""]) {
		p.send({ t: "signin", how: "email", email: bad });
		expect(await p.recv()).toMatchObject({ err: "email" });
	}
});

const idToken = (claims: object) =>
	`x.${btoa(JSON.stringify(claims)).replaceAll("+", "-").replaceAll("/", "_").replaceAll("=", "")}.x`;

it.each([
	["google", "http://127.0.0.1:50123", "https://accounts.google.com", "g-client"],
	[
		"microsoft",
		"http://localhost:50123",
		"https://login.microsoftonline.com/9188040d-6c67-4c5b-b112-36a304b66dad/v2.0",
		"m-client",
	],
])("signs in with %s", async (how, redirect, iss, aud) => {
	await setUp();
	const [p] = await person(await newKey());
	const email = mailbox();
	const calls: Array<URLSearchParams> = [];
	const attempt = async (change: object, back = redirect) => {
		p.send({ t: "signin", how });
		const { url = "" } = await p.recv();
		const q = new URL(url).searchParams;
		expect(q.get("client_id")).toBe(aud);
		expect(url).not.toContain("secret");
		vi.stubGlobal("fetch", async (_: string, init: RequestInit) => {
			calls.push(init.body as URLSearchParams);
			const good = { iss, aud, nonce: q.get("nonce"), exp: Date.now() / 1000 + 300 };
			return Response.json({
				id_token: idToken({ ...good, email, email_verified: true, ...change }),
			});
		});
		p.send({ t: "code", how, code: "from-browser", verifier: "v", redirect: back });
		return p.recv();
	};
	expect(await attempt({})).toEqual({ t: "signed", email });
	expect(Object.fromEntries(calls[0])).toMatchObject({
		code: "from-browser",
		code_verifier: "v",
		redirect_uri: redirect,
	});
	expect(calls[0].has("client_secret")).toBe(how === "google");
	const refused = { t: "error", err: "code" };
	expect(await attempt({ nonce: "someone else's" })).toEqual(refused);
	expect(await attempt({ aud: "another app" })).toEqual(refused);
	expect(await attempt({ iss: "https://evil.example" })).toEqual(refused);
	expect(await attempt({ exp: Date.now() / 1000 - 600 })).toEqual(refused);
	if (how === "google") expect(await attempt({ email_verified: false })).toEqual(refused);
	const before = calls.length;
	expect(await attempt({}, "https://evil.example/cb")).toEqual(refused);
	expect(calls).toHaveLength(before); // the code went nowhere
	p.send({ t: "code", how, code: "again", verifier: "v", redirect });
	expect(await p.recv()).toEqual(refused); // each start is good for one try
});

it("publishes what it keeps about people", async () => {
	const r = await exports.default.fetch("https://vview.example/privacy");
	expect(r.status).toBe(200);
	expect(await r.text()).toContain("Đăng xuất");
});
