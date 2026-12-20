const { withPage, EVIDENCE } = require("./rp2-browser");
withPage(async (page) => {
  await page.goto("http://localhost:3080/", {
    waitUntil: "networkidle",
    timeout: 60000,
  });
  await page.click("#full-width-tab-1");
  await page.waitForTimeout(2500);
  const items = page.locator('[role="treeitem"]');
  for (let i = 0; i < (await items.count()); i++) {
    if (/partition\(s\)/.test(await items.nth(i).innerText())) {
      await items.nth(i).click({ force: true });
      await page.waitForTimeout(400);
    }
  }
  let found = false;
  for (let i = 0; i < (await items.count()); i++) {
    if (/partition\(s\)/.test(await items.nth(i).innerText())) continue;
    await items.nth(i).click({ force: true });
    await page.waitForTimeout(600);
    if (await page.locator('button[aria-label="create share"]').count()) {
      found = true;
      console.log(
        "create share on row",
        i,
        JSON.stringify((await items.nth(i).innerText()).slice(0, 50)),
      );
      break;
    }
  }
  console.log("found", found);
  if (!found) return;
  await page.locator('button[aria-label="create share"]').first().click();
  await page.waitForTimeout(2000);
  await page.screenshot({
    path: `${EVIDENCE}/rp2-056-debug-create-dialog.png`,
  });
  const dlg = page.locator('[role="dialog"]');
  console.log("dialog count", await dlg.count());
  if (await dlg.count()) {
    console.log((await dlg.innerText()).slice(0, 1500));
    console.log("=== inputs ===");
    for (const el of await dlg.locator('input, [role="combobox"]').all()) {
      console.log(
        JSON.stringify({
          tag: await el.evaluate((e) => e.tagName),
          name: await el.getAttribute("name"),
          type: await el.getAttribute("type"),
          role: await el.getAttribute("role"),
          value: await el.inputValue().catch(() => null),
          text: (await el.innerText().catch(() => "")).trim().slice(0, 30),
        }),
      );
    }
    console.log(
      "history.state:",
      await page.evaluate(() => JSON.stringify(history.state)),
    );
    console.log("url:", page.url());
  }
}).catch((e) => {
  console.error("FAILED", e);
  process.exit(1);
});
