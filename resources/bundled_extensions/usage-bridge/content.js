// Launcher Usage Bridge — content.js
//
// Fully independent of the Usage Tracker extension: fetches usage data
// directly from claude.ai's own API (same-origin, cookies attached
// automatically by the browser — no cookie reading/decryption involved)
// and hands it to the launcher via the same CUT_USAGE console-bridge
// wrapper.js already listens for.
//
// Runs as a content script, NOT a background service worker — so it is
// NOT subject to MV3's ~30s service-worker idle termination. A plain
// setInterval here keeps working for as long as the tab stays open.
//
// Extensibility: add more exported fields here later (recent
// conversations, recent projects, etc.) without touching usage-tracker
// at all — this extension owns its own small, stable contract with the
// launcher.

const POLL_INTERVAL_MS = 60 * 1000; // 1 minute

// Diagnostics: the launcher's wrapper.js prints only console messages that start
// with EXT_LOG:, so everything we want to see in the --debug terminal goes through here.
const dbg = (...a) => console.log('EXT_LOG:[UsageBridge] ' + a.join(' '));
dbg('content script loaded on', location.href);

// Reads the ACTIVE org directly from the lastActiveOrg cookie, same as
// usage-tracker itself does — an account can belong to multiple orgs
// (personal + team), so /api/organizations[0] is not reliably the right
// one. lastActiveOrg is not HttpOnly, so document.cookie can read it.
function getOrgId() {
	const match = document.cookie
		.split('; ')
		.find((row) => row.startsWith('lastActiveOrg='));
	if (!match) throw new Error('lastActiveOrg cookie not found (not logged in yet?)');
	return decodeURIComponent(match.split('=')[1]);
}

// Mirrors usage-tracker's UsageData.fromAPIResponse exactly (shared/dataclasses.js):
// - New format: apiResponse.limits is a non-empty array of
//   { kind: 'session'|'weekly_all'|..., percent, resets_at (ISO string) }
// - Old format (used when limits[] is empty/absent): apiResponse.five_hour /
//   .seven_day = { utilization, resets_at (ISO string) } | null
function normalize(raw, orgId) {
	const toResetsAt = (iso) => (iso ? new Date(iso).getTime() : null);

	let session = null;
	let weekly = null;

	if (Array.isArray(raw.limits) && raw.limits.length > 0) {
		for (const entry of raw.limits) {
			const value = { percentage: entry.percent, resetsAt: toResetsAt(entry.resets_at) };
			if (entry.kind === 'session') session = value;
			else if (entry.kind === 'weekly_all') weekly = value;
		}
	} else {
		const parseLimit = (obj) => (obj ? { percentage: obj.utilization, resetsAt: toResetsAt(obj.resets_at) } : null);
		session = parseLimit(raw.five_hour);
		weekly = parseLimit(raw.seven_day);
	}

	return { limits: { session, weekly }, orgId };
}

// Optional fast-path: if usage-tracker is also installed, its sidebar
// already shows a fresher number (updated ~instantly from the SSE stream,
// vs. our own /usage fetch which lags the real server by a few minutes —
// see the "Session usage read straight off the completion stream" comment
// in its own usage_ui.js). We read that ALREADY-RENDERED text — no
// modification to usage-tracker, no shared storage, no messaging. If it
// isn't installed or its DOM shape ever changes, this silently returns
// nothing and we fall back to the plain API values below. Row order
// (session bar first, then weekly) mirrors UsageData.getActiveLimits(),
// which lists session before weekly.
function readDomPercentages() {
	const rows = document.querySelectorAll('.ut-bars-container .ut-limit-row');
	if (rows.length === 0) return null;

	const parsePct = (row) => {
		const spans = row.querySelectorAll('.text-xs');
		const pctSpan = spans[1]; // [0] = label, [1] = percentage — fixed append order in usage-tracker's own code
		if (!pctSpan) return null;
		const match = pctSpan.textContent.match(/(\d+)%/);
		return match ? Number(match[1]) : null;
	};

	return {
		session: rows[0] ? parsePct(rows[0]) : null,
		weekly: rows[1] ? parsePct(rows[1]) : null,
	};
}

function applyDomOverride(normalized) {
	const dom = readDomPercentages();
	if (!dom) return normalized;

	if (dom.session !== null) {
		normalized.limits.session = normalized.limits.session || { percentage: null, resetsAt: null };
		normalized.limits.session.percentage = dom.session;
	}
	if (dom.weekly !== null) {
		normalized.limits.weekly = normalized.limits.weekly || { percentage: null, resetsAt: null };
		normalized.limits.weekly.percentage = dom.weekly;
	}
	return normalized;
}

// An account that hasn't been used lately has no active limit windows: the API then
// reports no limits at all (and the Usage Tracker's sidebar says "Send a message to see
// your current limits"). That means nothing is used, so the launcher gets 0%, not "no
// reading". A weekly figure that is missing while the 5-hour one is reported stays
// unknown. Only an answer that looks like a usage response counts: an error body or a
// failed request doesn't.
function fillIdleLimits(raw, normalized) {
	if (!raw || typeof raw !== 'object' || !('limits' in raw || 'five_hour' in raw || 'seven_day' in raw)) return normalized;
	const isNum = (l) => l && typeof l.percentage === 'number';
	const hasSession = isNum(normalized.limits.session);
	const hasWeekly = isNum(normalized.limits.weekly);
	if (!hasSession) normalized.limits.session = { percentage: 0, resetsAt: null };
	if (!hasSession && !hasWeekly) normalized.limits.weekly = { percentage: 0, resetsAt: null };
	if (!hasSession) dbg('no active limits reported: counting as 0% used');
	return normalized;
}

async function exportUsageOnce() {
	try {
		const orgId = await getOrgId();
		const res = await fetch(`/api/organizations/${orgId}/usage`, { credentials: 'include' });
		if (!res.ok) {
			dbg('usage fetch FAILED, HTTP status', res.status);
			return;
		}
		const raw = await res.json();
		const normalized = fillIdleLimits(raw, applyDomOverride(normalize(raw, orgId)));
		dbg('org', orgId, '| session', JSON.stringify(normalized.limits.session), '| weekly', JSON.stringify(normalized.limits.weekly));
		console.log('CUT_USAGE:' + JSON.stringify(normalized));
		dbg('CUT_USAGE sent');
	} catch (err) {
		dbg('export FAILED:', err && err.message ? err.message : err);
	}
}

// Latest conversations of this account, for the launcher's "Recent conversations" screen.
// The list endpoint returns the account's chats; we sort by updated_at ourselves so the
// five we keep are the newest whatever order the server used.
async function exportRecentOnce() {
	try {
		const orgId = await getOrgId();
		let res = await fetch(`/api/organizations/${orgId}/chat_conversations?limit=30`, { credentials: 'include' });
		if (!res.ok) {
			dbg('conversations fetch with limit FAILED, HTTP status', res.status, '- retrying without it');
			res = await fetch(`/api/organizations/${orgId}/chat_conversations`, { credentials: 'include' });
		}
		if (!res.ok) {
			dbg('conversations fetch FAILED, HTTP status', res.status);
			return;
		}
		const raw = await res.json();
		const list = Array.isArray(raw) ? raw : Array.isArray(raw.data) ? raw.data : [];
		const conversations = list
			.map((c) => ({
				id: c.uuid || c.id || '',
				title: c.name || c.title || '',
				updatedAt: Date.parse(c.updated_at || c.created_at || '') || 0,
			}))
			.sort((a, b) => b.updatedAt - a.updatedAt)
			.slice(0, 5);
		console.log('CUT_RECENT:' + JSON.stringify({ conversations }));
		dbg('CUT_RECENT sent,', conversations.length, 'conversations');
	} catch (err) {
		dbg('recent export FAILED:', err && err.message ? err.message : err);
	}
}

// The launcher's Refresh button (wrapper.js fires this event in the page).
window.addEventListener('cut-refresh', () => {
	dbg('refresh requested by the launcher');
	exportUsageOnce();
	exportRecentOnce();
});

// A "Bridge" button inside Claude: next to the Usage Tracker's bars in the sidebar when
// they're there, else floating in the sidebar's corner. It re-reads usage and conversations
// right now and says when it last did.
const bridgeStartedAt = Date.now();
function installBridgeButton() {
	const bars = document.querySelector('.ut-bars-container');
	let btn = document.getElementById('cut-bridge-btn');
	if (!btn) {
		if (!bars && Date.now() - bridgeStartedAt < 15000) return; // give the sidebar time first
		btn = document.createElement('button');
		btn.id = 'cut-bridge-btn';
		btn.type = 'button';
		btn.textContent = '↻ Bridge';
		btn.title = 'Send usage and the latest conversations to the launcher now';
		btn.style.cssText = 'font:inherit;font-size:12px;cursor:pointer;padding:2px 10px;margin:4px 8px;border-radius:8px;' +
			'border:1px solid currentColor;background:transparent;color:inherit;opacity:.75;';
		btn.addEventListener('click', async () => {
			btn.disabled = true;
			btn.textContent = '↻ …';
			await Promise.all([exportUsageOnce(), exportRecentOnce()]);
			btn.disabled = false;
			btn.textContent = '↻ Bridge ✓ ' + new Date().toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
		});
	}
	if (bars && bars.parentElement) {
		if (btn.parentElement !== bars.parentElement) {
			btn.style.position = '';
			bars.parentElement.insertBefore(btn, bars.nextSibling);
		}
	} else if (!btn.isConnected) {
		btn.style.cssText += 'position:fixed;left:8px;bottom:64px;z-index:9999;';
		document.body.appendChild(btn);
	}
}
setInterval(installBridgeButton, 3000);

setTimeout(exportRecentOnce, 5000);
setInterval(exportRecentOnce, 2 * POLL_INTERVAL_MS);

// Export once shortly after the page settles, then keep polling as a
// baseline (covers accounts without usage-tracker installed, and the
// resetsAt/orgId fields that only come from the real API).
setTimeout(exportUsageOnce, 3000);
setInterval(exportUsageOnce, POLL_INTERVAL_MS);

// Fast path: fire an export the instant usage-tracker's sidebar text
// actually changes, instead of waiting up to a minute for the next poll.
// Debounced because a single usage update can touch several DOM nodes
// (percentage text, progress bar width, color) in the same tick.
(function watchUsageBarForChanges() {
	let debounceTimer = null;
	const scheduleExport = () => {
		clearTimeout(debounceTimer);
		debounceTimer = setTimeout(exportUsageOnce, 500);
	};

	const observer = new MutationObserver(scheduleExport);

	const attachWhenReady = () => {
		const container = document.querySelector('.ut-bars-container');
		if (container) {
			observer.observe(container, { childList: true, subtree: true, characterData: true });
			return true;
		}
		return false;
	};

	// usage-tracker's sidebar may not exist yet on first paint — retry
	// attaching every few seconds until it does. Harmless no-op forever
	// if usage-tracker isn't installed at all.
	if (!attachWhenReady()) {
		const retry = setInterval(() => {
			if (attachWhenReady()) clearInterval(retry);
		}, 3000);
	}
})();
