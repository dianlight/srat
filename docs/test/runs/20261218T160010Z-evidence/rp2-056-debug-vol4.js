const { withPage, EVIDENCE } = require("./rp2-browser");
withPage(async (page) => {
  await page.goto("http://localhost:3080/", {
    waitUntil: "networkidle",
    timeout: 60000,
  });
  await page.click("#full-width-tab-1");
  await page.waitForTimeout(2500);
  await page
    .locator('[role="treeitem"]', { hasText: "WD PC SN740" })
    .first()
    .click();
  await page.waitForTimeout(1000);
  const items = page.locator('[role="treeitem"]');
  const n = await items.count();
  const rows = [];
  for (let i = 0; i < n; i++) {
    const t = (await items.nth(i).innerText())
      .slice(0, 60)
      .replace(/\n+/g, " / ");
    rows.push({ i, t });
  }
  console.log("rows:", JSON.stringify(rows, null, 1));
  for (let i = 0; i < n; i++) {
    const t = await items.nth(i).innerText();
    if (/partition\(s\)/.test(t)) continue;
    await items.nth(i).click({ force: true });
    await page.waitForTimeout(900);
    const body = await page.locator("body").innerText();
    const m = body.match(/Partition Information\nName\n([^\n]+)/);
    const actions = await page.evaluate(() =>
      [...document.querySelectorAll("button[aria-label]")]
        .map((b) => b.getAttribute("aria-label"))
        .filter((a) => /share|mount/i.test(a)),
    );
    console.log(
      JSON.stringify({
        i,
        tree: t.slice(0, 40).replace(/\n+/g, "/"),
        panelName: m && m[1],
        actions,
      }),
    );
  }
}).catch((e) => {
  console.error("FAILED", e);
  process.exit(1);
});
