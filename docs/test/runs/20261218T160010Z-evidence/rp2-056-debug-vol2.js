const { withPage, EVIDENCE } = require("./rp2-browser");
withPage(async (page) => {
  await page.goto("http://localhost:3080/", {
    waitUntil: "networkidle",
    timeout: 60000,
  });
  await page.click("#full-width-tab-1");
  await page.waitForTimeout(2500);
  const wd = page
    .locator('[role="treeitem"]', { hasText: "WD PC SN740" })
    .first();
  console.log("wd count", await wd.count());
  await wd.click();
  await page.waitForTimeout(1000);
  console.log("=== treeitems ===");
  for (const el of await page.locator('[role="treeitem"]').all()) {
    console.log(JSON.stringify((await el.innerText()).slice(0, 80)));
  }
  // select the WD part1
  const part = page
    .locator('[role="treeitem"]', { hasText: "WD PC SN740" })
    .filter({ hasText: "part" })
    .last();
  console.log(
    "part matches:",
    await page.locator('[role="treeitem"]', { hasText: "WD PC SN740" }).count(),
  );
  const leaves = page.locator('[role="treeitem"]');
  const count = await leaves.count();
  for (let i = 0; i < count; i++) {
    const t = await leaves.nth(i).innerText();
    if (t.includes("WD PC SN740") && !/partition\(s\)/.test(t)) {
      console.log("CLICKING", JSON.stringify(t.slice(0, 80)));
      await leaves.nth(i).click();
      break;
    }
  }
  await page.waitForTimeout(1500);
  await page.screenshot({
    path: `${EVIDENCE}/rp2-056-debug-volume-selected.png`,
    fullPage: true,
  });
  console.log("=== buttons after selecting partition ===");
  for (const el of await page.locator("button").all()) {
    const t = (await el.innerText().catch(() => "")).trim();
    const a = await el.getAttribute("aria-label");
    if (
      (t || a) &&
      ![
        "DASHBOARD",
        "VOLUMES",
        "SHARES",
        "USERS",
        "SETTINGS",
        "SMB.CONF",
        "API DOCS",
      ].includes(t)
    )
      console.log(
        JSON.stringify({
          t,
          a,
          disabled: await el.isDisabled().catch(() => null),
        }),
      );
  }
  console.log("=== panel text ===");
  console.log((await page.locator("body").innerText()).slice(0, 2500));
}).catch((e) => {
  console.error("FAILED", e);
  process.exit(1);
});
