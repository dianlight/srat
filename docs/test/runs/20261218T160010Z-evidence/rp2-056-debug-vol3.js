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
  await page.waitForTimeout(800);
  // select SRATLBL01 (part1)
  await page
    .locator('[role="treeitem"]', { hasText: "SRATLBL01" })
    .first()
    .click();
  await page.waitForTimeout(1200);
  console.log("=== show more menu (part1) ===");
  await page.locator('button[aria-label="show more"]').click({ force: true });
  await page.waitForTimeout(800);
  for (const el of await page.locator('[role="menuitem"]').all()) {
    console.log(JSON.stringify({ text: (await el.innerText()).trim() }));
  }
  console.log(
    "popper:",
    (await page.locator('.MuiPopper-root, [role="menu"]').allInnerTexts())
      .join(" || ")
      .slice(0, 600),
  );
  await page.screenshot({
    path: `${EVIDENCE}/rp2-056-debug-vol-part1.png`,
    fullPage: true,
  });
  console.log("=== panel text part1 ===");
  const body = await page.locator("body").innerText();
  console.log(
    body
      .slice(
        body.indexOf("Disk Information") >= 0
          ? body.indexOf("Disk Information")
          : 0,
        3000,
      )
      .slice(0, 2500),
  );
}).catch((e) => {
  console.error("FAILED", e);
  process.exit(1);
});
