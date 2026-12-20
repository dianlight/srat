const { withPage, EVIDENCE } = require("./rp2-browser");
const SHARE = process.env.DEL_SHARE;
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
  await page.locator('button:has(svg[data-testid="EditIcon"])').first().click();
  await page.waitForTimeout(1200);
  await page.getByRole("button", { name: "DELETE" }).click();
  await page.waitForTimeout(1200);
  await page.screenshot({ path: `${EVIDENCE}/rp2-055-debug-confirm.png` });
  const dlg = page.locator('[role="dialog"]');
  console.log("dialog count:", await dlg.count());
  if (await dlg.count()) {
    console.log("=== dialog text ===");
    console.log((await dlg.first().innerText()).slice(0, 1200));
    console.log("=== dialog inputs/buttons ===");
    for (const el of await dlg
      .first()
      .locator('input, button, [role="checkbox"]')
      .all()) {
      console.log(
        JSON.stringify({
          tag: await el.evaluate((e) => e.tagName),
          type: await el.getAttribute("type"),
          text: (await el.innerText().catch(() => "")).trim(),
          aria: await el.getAttribute("aria-label"),
          disabled: await el.isDisabled().catch(() => null),
        }),
      );
    }
  }
}).catch((e) => {
  console.error("FAILED", e);
  process.exit(1);
});
