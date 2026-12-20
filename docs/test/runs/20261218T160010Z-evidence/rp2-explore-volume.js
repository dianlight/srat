const { withPage, EVIDENCE } = require("./rp2-browser");

withPage(async (page, { consoleMsgs }) => {
  await page.goto("http://localhost:3080/", {
    waitUntil: "networkidle",
    timeout: 60000,
  });
  await page.click("#full-width-tab-2");
  await page.waitForTimeout(1500);
  await page.click("#create_new_share");
  await page.waitForTimeout(1000);
  const vol = page.locator('[role="dialog"] input[name="mount_point_data"]');
  await vol.click();
  await page.waitForTimeout(1200);
  console.log("=== OPTIONS (listbox) ===");
  for (const el of await page.locator('[role="option"]').all()) {
    console.log(
      JSON.stringify({ text: (await el.innerText()).trim().slice(0, 200) }),
    );
  }
  console.log("=== listbox text ===");
  const lb = page.locator('[role="listbox"]');
  if (await lb.count())
    console.log((await lb.first().innerText()).slice(0, 3000));
  await page.screenshot({ path: `${EVIDENCE}/rp2-explore-volume-options.png` });
  console.log("=== usage options ===");
  const usage = page.locator('[role="dialog"] input[name="usage"]');
  await usage.click();
  await page.waitForTimeout(800);
  for (const el of await page.locator('[role="option"]').all()) {
    console.log(
      JSON.stringify({ text: (await el.innerText()).trim().slice(0, 100) }),
    );
  }
}).catch((e) => {
  console.error("FAILED", e);
  process.exit(1);
});
