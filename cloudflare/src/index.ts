import { privacy } from "./privacy.ts";
import { sourceKey } from "./source.ts";

export { Hub } from "./hub.ts";

export default {
	async fetch(request, env, ctx): Promise<Response> {
		const { pathname, host } = new URL(request.url);
		if (pathname === "/healthz") {
			return new Response("ok");
		}
		if (pathname === "/privacy") {
			return privacy();
		}
		if (pathname !== "/ws") {
			return new Response("Not found", { status: 404 });
		}
		if (request.headers.get("Upgrade")?.toLowerCase() !== "websocket") {
			return new Response("Expected WebSocket", { status: 426 });
		}
		// The app sends no Origin. A web page on another site has no business here.
		const origin = request.headers.get("Origin");
		if (origin !== null && (!URL.canParse(origin) || new URL(origin).host !== host)) {
			return new Response("Forbidden", { status: 403 });
		}
		const src = sourceKey(request.headers.get("CF-Connecting-IP"));
		if (!(await env.HELLOS.limit({ key: src })).success) {
			return new Response("Too many requests", { status: 429 });
		}
		// Any machine may call any other, so all of them meet in one object.
		// It only introduces them; pictures and input never pass through it.
		const hub = ctx.exports.Hub.getByName("hub", { locationHint: "apac" });
		const forwarded = new Request(request);
		forwarded.headers.set("X-VView-Source", src);
		forwarded.headers.set("X-VView-Host", host);
		return hub.fetch(forwarded);
	},
} satisfies ExportedHandler<Env>;
