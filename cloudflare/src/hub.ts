import { DurableObject } from "cloudflare:workers";

import {
	authorizeURL,
	digest,
	isProvider,
	mailCode,
	methods,
	newCode,
	parseEmail,
	redeem,
} from "./accounts.ts";
import type { Accounts } from "./accounts.ts";
import {
	decode,
	encode,
	isTopic,
	MAX_MESSAGE,
	parse,
	parseID,
	parseTopics,
	verifyAuth,
} from "./protocol.ts";
import type { ICE, Msg, Role } from "./protocol.ts";

const AUTH_TIMEOUT = 10_000;
const HOUR = 3_600_000;
const FLOOD_WINDOW = 10_000;
const FLOOD_LIMIT = 600;
const SESSIONS_PER_VIEWER = 4;
const CALLS_REMEMBERED = 100;
const TURN_PER_HOUR = 60;
const TURN_TTL = 12 * 3600; // seconds; bounds how long one session can be relayed
const SIGNED_IN_FOR = 180 * 24 * HOUR;
const CODE_FOR = 10 * 60_000;
const CODE_TRIES = 5;
/** Codes sent per hour to one address, for one device and from one source. */
const CODES = { to: 3, dev: 5, src: 10 };
const CODES_IN_ALL = 200;
/** Phones waiting to wake machines, from one source. */
const PHONES_PER_SOURCE = 20;
const MAX_WAKE_CALL = 400;
const STUN: ICE = { urls: ["stun:stun.cloudflare.com:3478"] };

/**
 * What is known about one socket. It is stored with the socket, because the
 * hub is unloaded from memory whenever nobody is talking.
 */
interface State {
	cid: string;
	src: string;
	/** The name this server was reached under. */
	host: string;
	stage: "hello" | "auth" | "verifying" | "ready" | "phone" | "gone";
	role?: Role;
	pub?: string;
	nonce?: string;
	id?: string;
	/** Whether the device answered in a way meant for this server alone. */
	bound?: boolean;
	/** Open sessions, with the cid of the other side. */
	calls: Array<{ sid: string; peer: string }>;
	/** Which calls a phone waits for. */
	topics?: Array<string>;
	/** The last call to a phone, for its answer to find the way back. */
	ring?: string;
}

interface Conn {
	ws: WebSocket;
	st: State;
	timer: ReturnType<typeof setTimeout> | null;
	flood: { n: number; since: number };
}

interface Session {
	sid: string;
	viewer: Conn;
	host: Conn;
}

interface TurnReply {
	iceServers?: Array<{ urls?: Array<string>; username?: string; credential?: string }>;
}

/**
 * The rendezvous point, doing the same job as internal/server: it hands out
 * IDs, knows which machines are online and passes on handshake packets that
 * it cannot read.
 */
export class Hub extends DurableObject<Env> {
	private readonly conns = new Map<string, Conn>();
	private readonly hosts = new Map<string, Conn>();
	private readonly sessions = new Map<string, Session>();

	constructor(ctx: DurableObjectState, env: Env) {
		super(ctx, env);
		ctx.storage.sql.exec(`
			CREATE TABLE IF NOT EXISTS devices (pub TEXT PRIMARY KEY, id TEXT NOT NULL UNIQUE) WITHOUT ROWID;
			CREATE TABLE IF NOT EXISTS quota (key TEXT PRIMARY KEY, n INTEGER NOT NULL, until INTEGER NOT NULL) WITHOUT ROWID;
			CREATE TABLE IF NOT EXISTS people (id TEXT PRIMARY KEY, email TEXT NOT NULL, since INTEGER NOT NULL) WITHOUT ROWID;
			CREATE TABLE IF NOT EXISTS codes (id TEXT PRIMARY KEY, email TEXT NOT NULL, hash TEXT NOT NULL, tries INTEGER NOT NULL, until INTEGER NOT NULL) WITHOUT ROWID;
		`);
		this.wake();
	}

	/** Rebuilds the maps from what was stored with each socket. */
	private wake(): void {
		for (const ws of this.ctx.getWebSockets()) {
			const st = stateOf(ws);
			if (st === null || st.stage === "gone") {
				continue;
			}
			const c: Conn = { ws, st, timer: null, flood: { n: 0, since: 0 } };
			this.conns.set(st.cid, c);
			if (st.role === "host" && st.id !== undefined) {
				this.hosts.set(st.id, c);
			}
		}
		for (const c of this.conns.values()) {
			for (const { sid, peer: cid } of c.st.calls) {
				const peer = this.conns.get(cid);
				if (!peer) {
					this.forget(c, sid); // it left, which is what woke us
					send(c, { t: "close", sid });
				} else if (c.st.role === "viewer") {
					this.sessions.set(sid, { sid, viewer: c, host: peer });
				}
			}
		}
	}

	override fetch(request: Request): Response {
		const { 0: client, 1: server } = new WebSocketPair();
		const c: Conn = {
			ws: server,
			st: {
				cid: token(),
				src: request.headers.get("X-VView-Source") ?? "unknown",
				host: request.headers.get("X-VView-Host") ?? "",
				stage: "hello",
				calls: [],
			},
			timer: null,
			flood: { n: 0, since: 0 },
		};
		this.ctx.acceptWebSocket(server);
		this.save(c);
		this.conns.set(c.st.cid, c);
		c.timer = setTimeout(() => this.drop(c, 1008, "timeout"), AUTH_TIMEOUT);
		return new Response(null, { status: 101, webSocket: client });
	}

	override async webSocketMessage(ws: WebSocket, raw: string | ArrayBuffer): Promise<void> {
		const c = this.find(ws);
		if (!c) {
			return;
		}
		if ((typeof raw === "string" ? raw.length : raw.byteLength) > MAX_MESSAGE) {
			this.drop(c, 1009, "too big");
			return;
		}
		if (flooding(c)) {
			this.drop(c, 1008, "too many messages");
			return;
		}
		const m = parse(raw);
		if (!m) {
			this.drop(c, 1007, "bad message");
			return;
		}
		switch (c.st.stage) {
			case "hello":
				this.hello(c, m);
				return;
			case "auth":
				await this.authenticate(c, m);
				return;
			case "ready":
				await this.handle(c, m);
				return;
			case "phone":
				this.woke(c, m);
				return;
			default:
				this.refuse(c, "bad");
		}
	}

	override webSocketClose(ws: WebSocket): void {
		const c = this.find(ws);
		if (c) {
			this.drop(c);
		}
	}

	override webSocketError(ws: WebSocket): void {
		const c = this.find(ws);
		if (c) {
			this.drop(c);
		}
	}

	private find(ws: WebSocket): Conn | undefined {
		const st = stateOf(ws);
		return st ? this.conns.get(st.cid) : undefined;
	}

	private hello(c: Conn, m: Msg): void {
		if (m.t === "watch") {
			this.watch(c, m);
			return;
		}
		if (m.t !== "hello" || (m.role !== "host" && m.role !== "viewer")) {
			this.refuse(c, "bad");
			return;
		}
		c.st.role = m.role;
		c.st.pub = m.pub ?? "";
		c.st.nonce = encode(crypto.getRandomValues(new Uint8Array(32)));
		c.st.stage = "auth";
		this.save(c);
		send(c, { t: "challenge", nonce: c.st.nonce });
	}

	private async authenticate(c: Conn, m: Msg): Promise<void> {
		const { role } = c.st;
		const pub = decode(c.st.pub);
		const nonce = decode(c.st.nonce);
		const sig = decode(m.sig);
		if (m.t !== "auth" || !role || pub?.length !== 32 || !nonce || !sig) {
			this.refuse(c, "auth");
			return;
		}
		c.st.stage = "verifying"; // a message arriving meanwhile is refused
		const ok = await verifyAuth(pub, nonce, sig, role);
		const sig2 = decode(m.sig2);
		const bound = ok && !!sig2?.length && (await verifyAuth(pub, nonce, sig2, role, c.st.host));
		if (!this.alive(c)) {
			return;
		}
		if (!ok) {
			this.refuse(c, "auth");
			return;
		}
		// Encoded again, so that one key cannot be spelled in several ways.
		const id = this.identify(encode(pub), c.st.src);
		if (id === null) {
			this.refuse(c, "rate");
			return;
		}
		clearTimeout(c.timer);
		const { cid, src, host } = c.st;
		c.st = { cid, src, host, stage: "ready", role, id, bound, calls: [] };
		this.save(c);
		if (role === "host") {
			const old = this.hosts.get(id);
			this.hosts.set(id, c);
			if (old) {
				this.drop(old, 1000, "replaced");
			} // the same machine came back
		}
		const welcome: Msg = { t: "welcome", id, ice: [STUN] };
		const ways = methods(this.accounts());
		if (role === "viewer" && ways.length > 0) {
			Object.assign(welcome, { methods: ways, need: this.accounts().required });
			const email = this.emailOf(c);
			if (email !== null) {
				welcome.email = email;
			}
		}
		send(c, welcome);
	}

	/** Returns the device's permanent ID, or null if its source made too many. */
	private identify(pub: string, src: string): string | null {
		const { sql } = this.ctx.storage;
		const [known] = sql.exec<{ id: string }>("SELECT id FROM devices WHERE pub = ?", pub).toArray();
		if (known) {
			return known.id;
		}
		if (!this.take(`id|${src}`, this.env.NEW_IDS_PER_HOUR)) {
			return null;
		}
		for (;;) {
			const id = String(100_000_000 + randomBelow(900_000_000));
			const added = sql.exec(
				"INSERT INTO devices (pub, id) VALUES (?, ?) ON CONFLICT DO NOTHING RETURNING id",
				pub,
				id,
			);
			if (added.toArray().length > 0) {
				return id;
			}
		}
	}

	/** Uses up one of `limit` per hour. Kept in storage to survive unloading. */
	private take(key: string, limit: number): boolean {
		const { sql } = this.ctx.storage;
		const now = Date.now();
		const [q] = sql
			.exec<{ n: number }>("SELECT n FROM quota WHERE key = ? AND until > ?", key, now)
			.toArray();
		if (q && q.n >= limit) {
			return false;
		}
		if (q) {
			sql.exec("UPDATE quota SET n = n + 1 WHERE key = ?", key);
		} else {
			sql.exec("DELETE FROM quota WHERE until <= ?", now);
			sql.exec("INSERT INTO quota (key, n, until) VALUES (?, 1, ?)", key, now + HOUR);
		}
		return true;
	}

	private accounts(): Accounts {
		const e = this.env;
		return {
			client: { google: e.GOOGLE_CLIENT_ID, microsoft: e.MICROSOFT_CLIENT_ID },
			googleSecret: e.GOOGLE_CLIENT_SECRET,
			mail: e.MAIL,
			mailFrom: e.MAIL_FROM,
			required: e.SIGN_IN_REQUIRED === "yes",
		};
	}

	/** Who is at this device, if they signed in from it not too long ago. */
	private emailOf(c: Conn): string | null {
		if (c.st.bound !== true || c.st.id === undefined) {
			return null;
		}
		const [p] = this.ctx.storage.sql
			.exec<{ email: string }>(
				"SELECT email FROM people WHERE id = ? AND since > ?",
				c.st.id,
				Date.now() - SIGNED_IN_FOR,
			)
			.toArray();
		return p?.email ?? null;
	}

	private signedIn(c: Conn, email: string): void {
		this.ctx.storage.sql.exec(
			"INSERT INTO people (id, email, since) VALUES (?1, ?2, ?3) ON CONFLICT (id) DO UPDATE SET email = ?2, since = ?3",
			c.st.id,
			email,
			Date.now(),
		);
		send(c, { t: "signed", email });
	}

	private async signIn(c: Conn, m: Msg): Promise<void> {
		const { sql } = this.ctx.storage;
		const a = this.accounts();
		const { id } = c.st;
		const fail = (err: string) => send(c, { t: "error", err });
		if (c.st.role !== "viewer" || c.st.bound !== true || id === undefined) {
			fail("bad");
			return;
		}
		if (m.t === "signout") {
			sql.exec("DELETE FROM people WHERE id = ?", id);
			sql.exec("DELETE FROM codes WHERE id = ?", id);
			send(c, { t: "signed", email: "" });
			return;
		}
		if (!methods(a).includes(m.how ?? "")) {
			fail("bad");
			return;
		}
		if (m.t === "signin" && isProvider(m.how)) {
			c.st.nonce = encode(crypto.getRandomValues(new Uint8Array(24)));
			this.save(c);
			send(c, { t: "signin", how: m.how, url: authorizeURL(a, m.how, c.st.nonce) });
		} else if (m.t === "code" && isProvider(m.how)) {
			const { nonce } = c.st;
			delete c.st.nonce; // good for one try
			this.save(c);
			if (nonce === undefined || !this.take(`oauth|${c.st.src}`, 30)) {
				fail(nonce === undefined ? "code" : "rate");
				return;
			}
			const { code = "", verifier = "", redirect = "" } = m;
			const email = await redeem(a, m.how, { code, verifier, redirect }, nonce);
			if (!this.alive(c)) {
				return;
			}
			if (email === null) {
				fail("code");
			} else {
				this.signedIn(c, email);
			}
		} else if (m.t === "signin") {
			const email = parseEmail(m.email);
			if (email === null) {
				fail("email");
				return;
			}
			if (
				!this.take(`mail-src|${c.st.src}`, CODES.src) ||
				!this.take(`mail-dev|${id}`, CODES.dev) ||
				!this.take(`mail-to|${email}`, CODES.to) ||
				!this.take("mail", CODES_IN_ALL)
			) {
				fail("codes");
				return;
			}
			const code = newCode();
			sql.exec("DELETE FROM codes WHERE id = ? OR until < ?", id, Date.now());
			sql.exec(
				"INSERT INTO codes (id, email, hash, tries, until) VALUES (?, ?, ?, 0, ?)",
				id,
				email,
				await digest(id, email, code),
				Date.now() + CODE_FOR,
			);
			const sent = await mailCode(a, email, code);
			if (this.alive(c)) {
				send(c, sent ? { t: "signin", how: "email", email } : { t: "error", err: "mail" });
			}
		} else {
			const typed = (m.code ?? "").replaceAll(/\s/g, "");
			// Counted before comparing, so that trying many at once gains nothing.
			const [kept] = sql
				.exec<{ email: string; hash: string }>(
					"UPDATE codes SET tries = tries + 1 WHERE id = ? AND until > ? AND tries < ? RETURNING email, hash",
					id,
					Date.now(),
					CODE_TRIES,
				)
				.toArray();
			if (!kept || (await digest(id, kept.email, typed)) !== kept.hash) {
				fail("code");
				return;
			}
			sql.exec("DELETE FROM codes WHERE id = ?", id);
			this.signedIn(c, kept.email);
		}
	}

	private async handle(c: Conn, m: Msg): Promise<void> {
		if (m.t === "signin" || m.t === "code" || m.t === "signout") {
			await this.signIn(c, m);
			return;
		}
		if (m.t === "connect") {
			await this.call(c, m);
			return;
		}
		if (m.t === "wake") {
			await this.ring(c, m);
			return;
		}
		const s = this.sessions.get(m.sid ?? "");
		if (!s || (s.viewer !== c && s.host !== c)) {
			return;
		}
		if (m.t === "relay") {
			send(c === s.host ? s.viewer : s.host, { t: "relay", sid: s.sid, data: m.data });
		} else if (m.t === "close") {
			this.end(s, c);
		} else if (m.t === "turn" && c === s.host) {
			// Only the host may ask, and it does so after checking the password.
			const ice = await this.turn(c);
			send(c, { t: "turn", sid: s.sid, ice });
		}
	}

	/** Makes c a phone, which stays to hear of calls and can do nothing else. */
	private watch(c: Conn, m: Msg): void {
		const topics = parseTopics(m.topics);
		if (topics === null) {
			this.refuse(c, "bad");
			return;
		}
		const same = [...this.conns.values()].filter(
			(p) => p.st.stage === "phone" && p.st.src === c.st.src,
		);
		if (same.length >= PHONES_PER_SOURCE) {
			this.refuse(c, "rate");
			return;
		}
		clearTimeout(c.timer);
		c.st.stage = "phone";
		c.st.topics = topics;
		this.save(c);
	}

	/** Passes a call on to the phones; whether it is genuine only they can tell. */
	private async ring(c: Conn, m: Msg): Promise<void> {
		const fail = (err: string) => send(c, { t: "error", err });
		const { topic, data = "" } = m;
		if (c.st.role !== "viewer" || !isTopic(topic) || data.length > MAX_WAKE_CALL) {
			fail("bad");
			return;
		}
		const { success } = await this.env.CONNECTS.limit({ key: c.st.src });
		if (!this.alive(c)) {
			return;
		}
		if (!success) {
			fail("rate");
			return;
		}
		if (this.mustSignIn(c)) {
			fail("signin");
			return;
		}
		const phones = [...this.conns.values()].filter((p) => p.st.topics?.includes(topic));
		if (phones.length === 0) {
			fail("nophone");
			return;
		}
		c.st.ring = token();
		this.save(c);
		send(c, { t: "ringing" });
		for (const p of phones) {
			send(p, { t: "wake", sid: c.st.ring, topic, data });
		}
	}

	/** Tells the viewer what became of its call. */
	private woke(phone: Conn, m: Msg): void {
		if (m.t !== "woke" || m.sid === undefined) {
			this.refuse(phone, "bad");
			return;
		}
		for (const c of this.conns.values()) {
			if (c.st.ring === m.sid) {
				send(c, m.err === undefined ? { t: "woke" } : { t: "woke", err: m.err });
			}
		}
	}

	private mustSignIn(c: Conn): boolean {
		const a = this.accounts();
		return a.required && methods(a).length > 0 && this.emailOf(c) === null;
	}

	private async call(c: Conn, m: Msg): Promise<void> {
		const fail = (err: string) => send(c, { t: "error", err, target: m.target });
		if (c.st.role !== "viewer") {
			fail("bad");
			return;
		}
		const { success } = await this.env.CONNECTS.limit({ key: c.st.src });
		if (!this.alive(c)) {
			return;
		}
		if (!success || c.st.calls.length >= SESSIONS_PER_VIEWER) {
			fail("rate");
			return;
		}
		const id = parseID(m.target);
		if (id === null) {
			fail("bad");
			return;
		}
		const email = this.emailOf(c);
		if (this.mustSignIn(c)) {
			fail("signin");
			return;
		}
		const host = this.hosts.get(id);
		if (!host) {
			fail("offline");
			return;
		}
		const sid = token();
		this.sessions.set(sid, { sid, viewer: c, host });
		this.remember(c, sid, host);
		this.remember(host, sid, c);
		send(c, { t: "connected", sid, target: id });
		const incoming: Msg = { t: "incoming", sid, from: c.st.id, src: c.st.src };
		if (email !== null) {
			incoming.email = email;
		}
		send(host, incoming);
	}

	/** Relay access for two machines that cannot reach each other directly. */
	private async turn(host: Conn): Promise<Array<ICE>> {
		const { TURN_API, TURN_KEY_ID, TURN_KEY_API_TOKEN } = this.env;
		if (!TURN_KEY_ID || !TURN_KEY_API_TOKEN) {
			return [STUN];
		}
		if (!this.take(`turn|${host.st.src}`, TURN_PER_HOUR)) {
			return [STUN];
		}
		try {
			const r = await fetch(`${TURN_API}/${TURN_KEY_ID}/credentials/generate-ice-servers`, {
				method: "POST",
				headers: {
					Authorization: `Bearer ${TURN_KEY_API_TOKEN}`,
					"Content-Type": "application/json",
				},
				body: JSON.stringify({ ttl: TURN_TTL, customIdentifier: host.st.id }),
				signal: AbortSignal.timeout(2500), // the host waits three seconds
			});
			if (!r.ok) {
				throw new Error(`status ${r.status}`);
			}
			const { iceServers = [] } = await r.json<TurnReply>();
			const relays = iceServers
				.filter((s) => s.username && s.credential)
				.map((s) => ({
					// One way in for ordinary networks and one for those that only
					// let web traffic through. The app tries every address it is
					// given, so the rest would just make connecting slower.
					urls: (s.urls ?? []).filter((u) =>
						/^turn:[^?]+:3478\?transport=udp$|^turns:[^?]+:443\?transport=tcp$/.test(u),
					),
					user: s.username,
					pass: s.credential,
				}))
				.filter((s) => s.urls.length > 0);
			return [STUN, ...relays];
		} catch (error) {
			console.error("TURN credentials:", error instanceof Error ? error.message : error);
			return [STUN]; // a direct connection may still work
		}
	}

	private end(s: Session, by?: Conn): void {
		if (!this.sessions.delete(s.sid)) {
			return;
		}
		for (const side of [s.viewer, s.host]) {
			this.forget(side, s.sid);
			if (side !== by) {
				send(side, { t: "close", sid: s.sid });
			}
		}
	}

	private remember(c: Conn, sid: string, peer: Conn): void {
		// There is room for 16 KB. A host with more callers than this merely
		// goes without a goodbye from the oldest.
		c.st.calls = [...c.st.calls, { sid, peer: peer.st.cid }].slice(-CALLS_REMEMBERED);
		this.save(c);
	}

	private forget(c: Conn, sid: string): void {
		c.st.calls = c.st.calls.filter((call) => call.sid !== sid);
		this.save(c);
	}

	private refuse(c: Conn, err: string): void {
		send(c, { t: "error", err });
		this.drop(c, 1008, err);
	}

	private drop(c: Conn, code?: number, reason?: string): void {
		if (!this.alive(c)) {
			return;
		}
		clearTimeout(c.timer);
		this.conns.delete(c.st.cid);
		if (c.st.id !== undefined && this.hosts.get(c.st.id) === c) {
			this.hosts.delete(c.st.id);
		}
		for (const s of this.sessions.values()) {
			if (s.viewer === c || s.host === c) {
				this.end(s, c);
			}
		}
		c.st.stage = "gone";
		this.save(c);
		if (code !== undefined) {
			c.ws.close(code, reason);
		}
	}

	private alive(c: Conn): boolean {
		return this.conns.get(c.st.cid) === c;
	}

	private save(c: Conn): void {
		try {
			c.ws.serializeAttachment(c.st);
		} catch {
			// The socket is already closed; nothing will ask for its state again.
		}
	}
}

function stateOf(ws: WebSocket): State | null {
	// oxlint-disable-next-line typescript/no-unsafe-assignment -- only save() writes it
	const st: State | null = ws.deserializeAttachment();
	return st;
}

function send(c: Conn, m: Msg): void {
	try {
		c.ws.send(JSON.stringify(m));
	} catch {
		// The socket is closing; its close event cleans up.
	}
}

function flooding(c: Conn): boolean {
	const now = Date.now();
	if (now - c.flood.since > FLOOD_WINDOW) {
		c.flood = { n: 0, since: now };
	}
	return ++c.flood.n > FLOOD_LIMIT;
}

function token(): string {
	return encode(crypto.getRandomValues(new Uint8Array(18)))
		.replaceAll("+", "-")
		.replaceAll("/", "_");
}

function randomBelow(n: number): number {
	const limit = Math.floor(2 ** 32 / n) * n;
	for (;;) {
		const [x = 0] = crypto.getRandomValues(new Uint32Array(1));
		if (x < limit) {
			return x % n;
		}
	}
}
