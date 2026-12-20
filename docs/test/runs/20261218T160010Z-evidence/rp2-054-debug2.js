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
  // hover the tree row to reveal inline actions
  const row = page.locator('[role="treeitem"]', { hasText: SHARE }).last();
  await row.hover();
  await page.waitForTimeout(800);
  await page.screenshot({ path: `${EVIDENCE}/rp2-054-debug-hover.png` });
  console.log("=== buttons after hover ===");
  for (const el of await page.locator("button").all()) {
    const aria = await el.getAttribute("aria-label");
    const txt = (await el.innerText().catch(() => "")).trim();
    if (aria || txt) console.log(JSON.stringify({ aria, txt }));
  }
  console.log("=== click show more ===");
  await page.locator('button[aria-label="show more"]').click();
  await page.waitForTimeout(800);
  await page.screenshot({ path: `${EVIDENCE}/rp2-054-debug-menu.png` });
  console.log(
    (
      await page
        .locator('[role="menu"]')
        .innerText()
        .catch((e) => "NO MENU: " + e.message)
    ).slice(0, 800),
  );
  console.log("=== menuitems ===");
  for (const el of await page.locator('[role="menuitem"]').all()) {
    console.log(JSON.stringify({ text: (await el.innerText()).trim() }));
  }
}).catch((e) => {
  console.error("FAILED", e);
  process.exit(1);
});
