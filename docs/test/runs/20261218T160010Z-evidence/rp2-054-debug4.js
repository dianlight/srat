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
  await page.locator('button:has(svg[data-testid="EditIcon"])').first().click();
  await page.waitForTimeout(1500);
  await page.screenshot({ path: `${EVIDENCE}/rp2-054-debug-after-pencil.png` });
  console.log("dialogs:", await page.locator('[role="dialog"]').count());
  console.log("=== main text after pencil ===");
  console.log((await page.locator("main").innerText()).slice(0, 3000));
  console.log("=== inputs ===");
  for (const el of await page
    .locator('main input, main [role="combobox"]')
    .all()) {
    console.log(
      JSON.stringify({
        tag: await el.evaluate((e) => e.tagName),
        type: await el.getAttribute("type"),
        name: await el.getAttribute("name"),
        role: await el.getAttribute("role"),
        value: await el.inputValue().catch(() => null),
        text: (await el.innerText().catch(() => "")).trim().slice(0, 30),
      }),
    );
  }
  console.log("=== buttons ===");
  for (const el of await page.locator("main button").all()) {
    console.log(
      JSON.stringify({
        txt: (await el.innerText().catch(() => "")).trim(),
        aria: await el.getAttribute("aria-label"),
        tid: await el.getAttribute("data-testid"),
      }),
    );
  }
}).catch((e) => {
  console.error("FAILED", e);
  process.exit(1);
});
