const { withPage, EVIDENCE } = require("./rp2-browser");
withPage(async (page) => {
  await page.goto("http://localhost:3080/", {
    waitUntil: "networkidle",
    timeout: 60000,
  });
  await page.click("#full-width-tab-2");
  await page.waitForTimeout(1500);
  await page
    .locator('[role="treeitem"]', { hasText: "Internal Shares" })
    .first()
    .click();
  await page.waitForTimeout(1000);
  console.log("=== p[aria-label] values ===");
  console.log(
    await page.evaluate(() =>
      [...document.querySelectorAll("p[aria-label]")].map((e) =>
        e.getAttribute("aria-label"),
      ),
    ),
  );
  console.log("=== treeitems innerText first 40 ===");
  for (const el of await page.locator('[role="treeitem"]').all()) {
    console.log(JSON.stringify((await el.innerText()).slice(0, 40)));
  }
  // Volumes tab
  await page.click("#full-width-tab-1");
  await page.waitForTimeout(2500);
  await page.screenshot({
    path: `${EVIDENCE}/rp2-056-debug-volumes.png`,
    fullPage: true,
  });
  console.log("=== VOLUMES body ===");
  console.log((await page.locator("body").innerText()).slice(0, 4000));
  console.log("=== buttons ===");
  for (const el of await page.locator("button").all()) {
    const t = (await el.innerText().catch(() => "")).trim();
    const a = await el.getAttribute("aria-label");
    if (t || a)
      console.log(
        JSON.stringify({
          t,
          a,
          disabled: await el.isDisabled().catch(() => null),
        }),
      );
  }
}).catch((e) => {
  console.error("FAILED", e);
  process.exit(1);
});
