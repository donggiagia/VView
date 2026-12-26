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
