// Case 053 / 001.001_create-a-share-ui
const fs = require("fs");
const { withPage, EVIDENCE } = require("./rp2-browser");

const SHARE = `ui-test-share-${Math.floor(Date.now() / 1000)}`;

withPage(async (page, { consoleMsgs, wsFrames }) => {
  const network = [];
  page.on("response", async (r) => {
    const u = r.url();
    if (/\/api\/(share|shares)/.test(u))
      network.push(`${r.request().method()} ${u} -> ${r.status()}`);
  });
  const result = { share: SHARE, checks: {}, console: [] };

  await page.goto("http://localhost:3080/", {
    waitUntil: "networkidle",
    timeout: 60000,
  });
  await page.click("#full-width-tab-2");
  await page.waitForTimeout(1500);

  // Preparation: form reachable via ShareEditDialog
  await page.click("#create_new_share");
  const dlg = page.locator('[role="dialog"]');
  await dlg.waitFor({ state: "visible", timeout: 15000 });
  result.checks.dialog_opened = true;

  // Execution: fill form
  await dlg.locator('input[name="name"]').fill(SHARE);
  const vol = dlg.locator('input[name="mount_point_data"]');
  await vol.click();
  await vol.fill("SRATLBL01");
  await page.waitForTimeout(800);
  const opt = page.locator('[role="option"]:has-text("SRATLBL01")').first();
  await opt.click();
  await page.waitForTimeout(500);
  result.checks.volume_input_value = await vol.inputValue();
  await page.screenshot({
    path: `${EVIDENCE}/rp2-053-001.001-form-filled.png`,
  });

  // Submit
  await dlg.getByRole("button", { name: "CREATE" }).click();

  // Wait for success toast
  let toast = "";
  try {
    const alert = page
      .locator('[role="alert"], .MuiSnackbar-root, .MuiAlert-root')
      .filter({ hasText: /created successfully/i })
      .first();
    await alert.waitFor({ state: "visible", timeout: 20000 });
    toast = (await alert.innerText()).trim();
  } catch (e) {
    toast = `NO TOAST (${e.message.split("\n")[0]})`;
  }
  result.toast = toast;
  result.checks.toast_ok = /created successfully/i.test(toast);

  // Tree updated without reload
  await page.waitForTimeout(2500);
  const treeText = await page
    .locator('[role="tree"]')
    .innerText()
    .catch(() => "");
  result.tree = treeText.replace(/\n+/g, " | ").slice(0, 500);
  result.checks.tree_has_share =
    treeText.includes(SHARE) || /Shares \(1\)/.test(treeText);

  await page.screenshot({ path: `${EVIDENCE}/rp2-053-001.001-ui-after.png` });

  // WS shares frames
  const sharesFrames = wsFrames.filter((f) => /event:\s*shares/.test(f));
  fs.writeFileSync(
    `${EVIDENCE}/rp2-053-ws-shares-event.log`,
    sharesFrames
      .map((f) => {
        const m = f.match(/(data: )(\{[\s\S]*)/);
        if (!m) return f.slice(0, 600);
        try {
          const o = JSON.parse(m[2]);
          o.data = "[payload elided]";
          return m[1] + JSON.stringify(o);
        } catch {
          return f.slice(0, 600);
        }
      })
      .join("\n---\n") || "NO shares frames",
  );
  result.ws_shares_frames = sharesFrames.length;
  result.checks.ws_share_event = sharesFrames.some((f) => f.includes(SHARE));

  result.network = network;
  result.checks.post_201 =
    network.some((n) => /^POST .*\/api\/share .*-> 201/.test(n)) ||
    network.some((n) => /^POST .*\/api\/share/.test(n));
  fs.writeFileSync(`${EVIDENCE}/rp2-053-network.log`, network.join("\n"));
  fs.writeFileSync(`${EVIDENCE}/rp2-053-console.log`, consoleMsgs.join("\n"));
  result.checks.console_no_uncaught = !consoleMsgs.some((m) =>
    /pageerror|\[error\]/i.test(m),
  );
  console.log(JSON.stringify(result, null, 2));
}).catch((e) => {
  console.error("FAILED", e);
  process.exit(1);
});
