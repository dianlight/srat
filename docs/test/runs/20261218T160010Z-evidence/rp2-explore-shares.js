const { withPage, EVIDENCE } = require("./rp2-browser");

withPage(async (page, { consoleMsgs }) => {
  await page.goto("http://localhost:3080/", {
    waitUntil: "networkidle",
    timeout: 60000,
  });
  await page.click("#full-width-tab-2");
  await page.waitForTimeout(2500);
  await page.screenshot({
    path: `${EVIDENCE}/rp2-explore-shares.png`,
    fullPage: false,
  });
  console.log("=== SHARES BODY ===");
  console.log(
    (await page.locator('main, [role="tabpanel"]').first().innerText()).slice(
      0,
      4000,
    ),
  );
  console.log("=== BUTTONS (aria-label / text / testid) ===");
  for (const el of await page.locator("button").all()) {
    const txt = (await el.innerText().catch(() => ""))
      .trim()
      .replace(/\n/g, " ");
    console.log(
      JSON.stringify({
        text: txt.slice(0, 60),
        aria: await el.getAttribute("aria-label"),
        testid: await el.getAttribute("data-testid"),
        id: await el.getAttribute("id"),
        title: await el.getAttribute("title"),
      }),
    );
  }
  console.log("=== TREE ITEMS ===");
  for (const el of await page.locator('[role="treeitem"]').all()) {
    console.log(
      JSON.stringify({
        text: (await el.innerText()).trim().replace(/\n/g, " | ").slice(0, 150),
        expanded: await el.getAttribute("aria-expanded"),
      }),
    );
  }
  console.log("=== TESTIDS IN DOM ===");
  const tids = await page.evaluate(() => [
    ...new Set(
      [...document.querySelectorAll("[data-testid]")].map((e) =>
        e.getAttribute("data-testid"),
      ),
    ),
  ]);
  console.log(tids.sort().join("\n"));
  console.log("=== CONSOLE ===");
  console.log(consoleMsgs.slice(-15).join("\n"));
}).catch((e) => {
  console.error("FAILED", e);
  process.exit(1);
});
