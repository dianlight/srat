const { withPage, EVIDENCE } = require("./rp2-browser");
const SHARE = process.env.EDIT_SHARE;
withPage(async (page) => {
  await page.goto("http://localhost:3080/", {
    waitUntil: "networkidle",
    timeout: 60000,
  });
  await page.click("#full-width-tab-2");
  await page.waitForTimeout(2000);
  const group = page
    .locator('[role="treeitem"]', { hasText: "None Shares" })
    .first();
  console.log("group count", await group.count());
  await group.click();
  await page.waitForTimeout(800);
  const row = page.locator('[role="treeitem"]', { hasText: SHARE }).last();
  console.log("row count", await row.count());
  await row.click();
  await page.waitForTimeout(1500);
  await page.screenshot({ path: `${EVIDENCE}/rp2-054-debug-details.png` });
  console.log("=== ALL BUTTONS ON PAGE ===");
  for (const el of await page.locator("button").all()) {
    const txt = (await el.innerText().catch(() => ""))
      .trim()
      .replace(/\n/g, " ");
    const aria = await el.getAttribute("aria-label");
    const tid = await el.getAttribute("data-testid");
    if (txt || aria || tid)
      console.log(JSON.stringify({ txt: txt.slice(0, 40), aria, tid }));
  }
  console.log("=== BODY (main) ===");
  console.log((await page.locator("body").innerText()).slice(0, 3500));
}).catch((e) => {
  console.error("FAILED", e);
  process.exit(1);
});
