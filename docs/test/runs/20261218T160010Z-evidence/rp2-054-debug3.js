const { withPage, EVIDENCE } = require("./rp2-browser");
const SHARE = process.env.EDIT_SHARE;
withPage(async (page) => {
  await page.goto("http://localhost:3080/", {
    waitUntil: "networkidle",
    timeout: 60000,
  });
  await page.click("#full-width-tab-2");
  await page.waitForTimeout(2000);
  await page
    .locator('[role="treeitem"]', { hasText: "None Shares" })
    .first()
    .click();
  await page.waitForTimeout(800);
  await page.locator('[role="treeitem"]', { hasText: SHARE }).last().click();
  await page.waitForTimeout(1200);
  await page.locator('button[aria-label="show more"]').click();
  await page.waitForTimeout(800);
  await page.screenshot({ path: `${EVIDENCE}/rp2-054-debug-menu.png` });
  console.log("=== menuitems ===");
  for (const el of await page.locator('[role="menuitem"]').all()) {
    console.log(JSON.stringify({ text: (await el.innerText()).trim() }));
  }
  console.log("=== menu text ===");
  console.log(
    (
      await page
        .locator('[role="menu"]')
        .innerText()
        .catch(() => "NO MENU")
    ).slice(0, 600),
  );
}).catch((e) => {
  console.error("FAILED", e);
  process.exit(1);
});
