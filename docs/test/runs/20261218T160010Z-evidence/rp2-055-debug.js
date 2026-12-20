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
  const row = page.locator('[role="treeitem"]', { hasText: SHARE }).last();
  await row.click();
  await page.waitForTimeout(1200);
  console.log("row html (trimmed):");
  console.log(
    (await row.innerHTML()).replace(/class="[^"]*"/g, "").slice(0, 2500),
  );
  console.log("=== row buttons ===");
  for (const el of await row.locator("button").all()) {
    console.log(
      JSON.stringify({
        aria: await el.getAttribute("aria-label"),
        tid: await el.getAttribute("data-testid"),
        title: await el.getAttribute("title"),
        txt: (await el.innerText().catch(() => "")).trim(),
      }),
    );
  }
  console.log("=== click show more in details panel ===");
  const sm = page.locator('button[aria-label="show more"]');
  console.log("show more count", await sm.count());
  if (await sm.count()) {
    await sm.first().click({ force: true });
    await page.waitForTimeout(1000);
    await page.screenshot({ path: `${EVIDENCE}/rp2-055-debug-showmore.png` });
    console.log(
      "menuitems:",
      await page.locator('[role="menuitem"]').count(),
      "listitems:",
      await page.locator('[role="listitem"]').count(),
    );
    console.log(
      "poppers text:",
      (
        await page
          .locator(
            '.MuiPopper-root, [role="menu"], [role="listbox"], [role="tooltip"]',
          )
          .allInnerTexts()
      )
        .join(" || ")
        .slice(0, 800),
    );
  }
}).catch((e) => {
  console.error("FAILED", e);
  process.exit(1);
});
