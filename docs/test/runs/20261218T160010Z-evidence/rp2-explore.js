const { withPage, EVIDENCE } = require("./rp2-browser");

withPage(async (page, { consoleMsgs }) => {
  await page.goto("http://localhost:3080/", {
    waitUntil: "networkidle",
    timeout: 60000,
  });
  await page.waitForTimeout(3000);
  await page.screenshot({
    path: `${EVIDENCE}/rp2-explore-load.png`,
    fullPage: true,
  });
  console.log("=== URL ===", page.url());
  console.log("=== BODY TEXT ===");
  console.log((await page.locator("body").innerText()).slice(0, 6000));
  console.log("=== CONSOLE ===");
  console.log(consoleMsgs.slice(0, 50).join("\n"));
  console.log("=== TABS ===");
  for (const el of await page.locator('[role="tab"]').all()) {
    console.log(
      JSON.stringify({
        text: (await el.innerText()).trim(),
        id: await el.getAttribute("id"),
        sel: await el.getAttribute("aria-selected"),
      }),
    );
  }
}).catch((e) => {
  console.error("FAILED", e);
  process.exit(1);
});
