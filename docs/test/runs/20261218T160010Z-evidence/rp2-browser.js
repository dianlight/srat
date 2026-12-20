// Private Playwright browser helper for rp2 regression run (shared MCP browser locked).
const {
  chromium,
} = require("/Users/ltarantino/Documents/Sources/srat/frontend/node_modules/playwright");

const EVIDENCE =
  "/Users/ltarantino/Documents/Sources/srat/docs/test/runs/20261218T160010Z-evidence";

async function withPage(fn, opts = {}) {
  const browser = await chromium.launch({ headless: true });
  const ctx = await browser.newContext({
    viewport: { width: 1680, height: 1050 },
    ...opts,
  });
  const page = await ctx.newPage();
  const consoleMsgs = [];
  page.on("console", (m) => consoleMsgs.push(`[${m.type()}] ${m.text()}`));
  page.on("pageerror", (e) => consoleMsgs.push(`[pageerror] ${e.message}`));
  const wsFrames = [];
  page.on("websocket", (ws) => {
    ws.on("framereceived", (f) =>
      wsFrames.push(String(f.payload).slice(0, 200000)),
    );
  });
  try {
    return await fn(page, { consoleMsgs, wsFrames, ctx, browser });
  } finally {
    await browser.close();
  }
}

module.exports = { withPage, EVIDENCE };
