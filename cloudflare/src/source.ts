/**
 * The name under which attempts from an address are counted. One IPv6
 * customer owns a whole /64, so the lower half of the address says nothing.
 */
export function sourceKey(ip: string | null): string {
	if (ip === null || ip === "") {
		return "unknown";
	}
	if (!ip.includes(":")) {
		return ip;
	}
	const v4 = /^::ffff:(\d+\.\d+\.\d+\.\d+)$/i.exec(ip);
	if (v4?.[1] !== undefined) {
		return v4[1];
	}
	const [head = "", tail] = ip.toLowerCase().split("::");
	const left = head === "" ? [] : head.split(":");
	const right = tail === undefined || tail === "" ? [] : tail.split(":");
	const zeros = tail === undefined ? 0 : Math.max(0, 8 - left.length - right.length);
	const groups = [...left, ...Array.from({ length: zeros }, () => "0"), ...right];
	const prefix = groups.slice(0, 4).map((g) => g.replace(/^0+(?=.)/, ""));
	return `${prefix.join(":")}::/64`;
}
