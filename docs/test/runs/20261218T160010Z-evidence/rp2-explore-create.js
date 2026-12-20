const { withPage, EVIDENCE } = require("./rp2-browser");

withPage(async (page, { consoleMsgs }) => {
  await page.goto("http://localhost:3080/", {
    waitUntil: "networkidle",
    timeout: 60000,
  });
  await page.click("#full-width-tab-2");
  await page.waitForTimeout(1500);
  await page.click("#create_new_share");
  await page.waitForTimeout(1500);
  await page.screenshot({ path: `${EVIDENCE}/rp2-explore-create-dialog.png` });
  const dlg = page.locator('[role="dialog"]');
  console.log("DIALOG COUNT", await dlg.count());
  console.log("=== DIALOG TEXT ===");
  console.log((await dlg.first().innerText()).slice(0, 3000));
  console.log("=== INPUTS ===");
  for (const el of await dlg
    .locator('input, textarea, select, [role="combobox"], [role="button"]')
    .all()) {
    console.log(
      JSON.stringify({
        tag: await el.evaluate((e) => e.tagName),
        type: await el.getAttribute("type"),
        name: await el.getAttribute("name"),
        id: await el.getAttribute("id"),
        label: await el.getAttribute("aria-label"),
        testid: await el.getAttribute("data-testid"),
        value: await el.inputValue().catch(() => null),
        text: (await el.innerText().catch(() => "")).trim().slice(0, 60),
      }),
    );
  }
  console.log("=== DIALOG BUTTONS ===");
  for (const el of await dlg.locator("button").all()) {
    console.log(
      JSON.stringify({
        text: (await el.innerText()).trim(),
        testid: await el.getAttribute("data-testid"),
        disabled: await el.isDisabled(),
      }),
    );
  }
  console.log("=== CONSOLE ===");
  console.log(consoleMsgs.slice(-10).join("\n"));
}).catch((e) => {
  console.error("FAILED", e);
  process.exit(1);
});
