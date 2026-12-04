package httpapi

import (
	"html/template"
	"net/http"
)

var landingPageTemplate = template.Must(template.New("landing").Parse(`<!DOCTYPE html>
<html lang="en">
<head>
	<meta charset="UTF-8">
	<meta name="viewport" content="width=device-width, initial-scale=1">
	<meta name="theme-color" content="#f6f8fb">
	<title>Task Platform API</title>
	<style>
		:root {
			color-scheme: light;
			font-family: Inter, ui-sans-serif, system-ui, -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif;
			color: #172033;
			background: #f6f8fb;
		}
		* { box-sizing: border-box; }
		body { margin: 0; min-height: 100vh; }
		main { width: min(920px, calc(100% - 40px)); margin: 0 auto; padding: 76px 0 48px; }
		.eyebrow { color: #64748b; font-size: 12px; font-weight: 700; letter-spacing: .12em; text-transform: uppercase; }
		h1 { margin: 14px 0 12px; font-size: clamp(32px, 6vw, 48px); letter-spacing: -.045em; }
		.intro { max-width: 620px; color: #64748b; font-size: 17px; line-height: 1.7; }
		.actions { display: flex; flex-wrap: wrap; gap: 12px; margin: 30px 0 42px; }
		a.button { display: inline-flex; align-items: center; padding: 12px 18px; border: 1px solid #dce3ed; border-radius: 9px; color: #26364d; background: white; font-size: 14px; font-weight: 650; text-decoration: none; }
		a.primary { color: white; border-color: #26364d; background: #26364d; }
		.panel { padding: 24px; border: 1px solid #e5eaf1; border-radius: 14px; background: white; box-shadow: 0 8px 30px rgb(31 45 61 / 4%); }
		.panel h2 { margin: 0 0 18px; font-size: 17px; }
		.status { display: inline-flex; align-items: center; gap: 9px; color: #64748b; font-size: 14px; }
		.dot { width: 9px; height: 9px; border-radius: 50%; background: #d69e36; }
		.dot.ok { background: #16a36a; }
		.dot.error { background: #dc5555; }
		.grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 16px; margin-top: 18px; }
		.endpoint { display: flex; align-items: baseline; gap: 12px; padding: 12px 0; border-top: 1px solid #edf0f5; }
		.method { width: 54px; flex-shrink: 0; color: #64748b; font-size: 11px; font-weight: 800; }
		code { color: #26364d; font-size: 13px; }
		.note { margin: 16px 0 0; color: #94a3b8; font-size: 12px; }
		footer { margin-top: 28px; color: #94a3b8; font-size: 12px; }
		@media (max-width: 640px) {
			main { padding-top: 48px; }
			.grid { grid-template-columns: 1fr; }
		}
	</style>
</head>
<body>
<main>
	<div class="eyebrow">Developer portal</div>
	<h1>Task Processing Platform</h1>
	<p class="intro">A Go backend API for reliable asynchronous task processing, powered by PostgreSQL, Redis Streams and background workers.</p>
	<div class="actions">
		<a class="button primary" href="{{.DashboardURL}}">Open Dashboard ↗</a>
		<a class="button" href="https://github.com/Arman9128/go-backend-engineering" target="_blank" rel="noopener noreferrer">View on GitHub ↗</a>
	</div>
	<section class="panel">
		<h2>API health</h2>
		<div class="status"><span id="status-dot" class="dot"></span><span id="status-text">Checking API status…</span></div>
	</section>
	<div class="grid">
		<section class="panel">
			<h2>Authentication</h2>
			<div class="endpoint"><span class="method">POST</span><code>/auth/register</code></div>
			<div class="endpoint"><span class="method">POST</span><code>/auth/login</code></div>
			<div class="endpoint"><span class="method">GET</span><code>/auth/me</code></div>
			<div class="endpoint"><span class="method">POST</span><code>/auth/logout</code></div>
		</section>
		<section class="panel">
			<h2>Tasks API</h2>
			<div class="endpoint"><span class="method">GET</span><code>/health</code></div>
			<div class="endpoint"><span class="method">GET</span><code>/tasks</code></div>
			<div class="endpoint"><span class="method">POST</span><code>/tasks</code></div>
			<div class="endpoint"><span class="method">GET</span><code>/tasks/{id}</code></div>
			<div class="endpoint"><span class="method">PATCH</span><code>/tasks/{id}/status</code></div>
			<p class="note">Task endpoints require authentication.</p>
		</section>
	</div>
	<footer>Task Processing Platform · Go Backend API</footer>
</main>
<script>
(async () => {
	const dot = document.getElementById("status-dot");
	const text = document.getElementById("status-text");
	try {
		const response = await fetch("/health", { headers: { Accept: "application/json" } });
		const health = await response.json();
		if (!response.ok || health.status !== "ok") throw new Error("unavailable");
		dot.classList.add("ok");
		text.textContent = "Operational · Database connected";
	} catch {
		dot.classList.add("error");
		text.textContent = "Service or database unavailable";
	}
})();
</script>
</body>
</html>`))

func (h *Handler) landingPage(dashboardURL string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")

		_ = landingPageTemplate.Execute(w, struct {
			DashboardURL string
		}{DashboardURL: dashboardURL})
	}
}
