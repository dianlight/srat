// Case 055 / 001.003_delete-a-share-ui (direct Delete button path in ShareEditForm)
const fs = require("fs");
const { withPage, EVIDENCE } = require("./rp2-browser");
const SHARE = process.env.DEL_SHARE;

function elideSharesFrame(f) {
  const m = f.match(/(event: shares\ndata: )(\[[\s\S]*)$/);
  if (!m) return f.slice(0, 400);
  try {
    const arr = JSON.parse(m[2]);
    return (
      m[1] + JSON.stringify(arr.map((s) => ({ name: s.name, usage: s.usage })))
    );
  } catch {
    return f.slice(0, 400);
  }
}

withPage(async (page, { consoleMsgs, wsFrames }) => {
  const network = [];
  page.on("response", async (r) => {
    const u = r.url();
    if (/\/api\/(share|shares)/.test(u))
      network.push(
        `${r.request().method()} ${u.replace("http://192.168.0.68:3000", "")} -> ${r.status()}`,
      );
  });
  const result = { share: SHARE, checks: {} };

  await page.goto("http://localhost:3080/", {
    waitUntil: "networkidle",
    timeout: 60000,
  });
  await page.click("#full-width-tab-2");
  await page.waitForTimeout(1500);
  await page
    .locator('[role="treeitem"]', { hasText: "None Shares" })
    .first()
    .click();
  await page.waitForTimeout(800);
  const row = page.locator('[role="treeitem"]', { hasText: SHARE }).last();
  await row.click();
  await page.waitForTimeout(1500);
  await page.screenshot({
    path: `${EVIDENCE}/rp2-055-edit-panel-before-delete.png`,
  });

  await page.locator('button:has(svg[data-testid="EditIcon"])').first().click();
  await page.waitForTimeout(1200);
  await page.getByRole("button", { name: "DELETE" }).click();
  const dlg = page.locator('[role="dialog"]');
  await dlg.waitFor({ state: "visible", timeout: 15000 });
  const dlgText = await dlg.innerText();
  result.dialog_text = dlgText.replace(/\n+/g, " | ").slice(0, 400);
  result.checks.dialog_title_ok = dlgText.includes(`Delete ${SHARE}?`);
  const ack = dlg.locator('input[type="checkbox"]');
  const ok = dlg.getByRole("button", { name: "OK" });
  result.checks.ack_required = await ok.isDisabled();
  await ack.check();
  await page.waitForTimeout(400);
  result.checks.ok_enabled_after_ack = !(await ok.isDisabled());
  await page.screenshot({ path: `${EVIDENCE}/rp2-055-confirm-dialog.png` });
  await ok.click();

  await page.waitForTimeout(3000);
  const treeText = await page
    .locator('[role="tree"]')
    .innerText()
    .catch(() => "");
  result.tree = treeText.replace(/\n+/g, " | ").slice(0, 500);
  result.checks.row_gone = !treeText.includes(SHARE);
  result.checks.group_decremented = !/None Shares \(1\)/.test(treeText);
  const bodyText = await page.locator("body").innerText();
  result.checks.panel_reset =
    /Select a share from the tree to view details/.test(bodyText);
  result.localStorage_selectedShareKey = await page.evaluate(() =>
    localStorage.getItem("shares.selectedShareKey"),
  );
  result.checks.localStorage_cleared =
    !result.localStorage_selectedShareKey ||
    !result.localStorage_selectedShareKey.includes(SHARE);
  result.checks.delete_204 = network.some((n) =>
    new RegExp(`^DELETE .*/api/share/${SHARE} -> 204`).test(n),
  );
  await page.screenshot({ path: `${EVIDENCE}/rp2-055-ui-after-delete.png` });

  // allow the async RESTART / shares broadcast to land
  await page.waitForTimeout(5000);
  const sharesFrames = wsFrames.filter((f) => /event: shares/.test(f));
  fs.writeFileSync(
    `${EVIDENCE}/rp2-055-ws-shares-event.log`,
    sharesFrames.map(elideSharesFrame).join("\n---\n") || "NO shares frames",
  );
  result.ws_shares_frames = sharesFrames.length;
  result.checks.ws_event_without_share = sharesFrames.some(
    (f) => !f.includes(SHARE) && f.includes('"name"'),
  );
  result.network = network;
  fs.writeFileSync(`${EVIDENCE}/rp2-055-network.log`, network.join("\n"));
  fs.writeFileSync(`${EVIDENCE}/rp2-055-console.log`, consoleMsgs.join("\n"));
  result.checks.console_no_uncaught = !consoleMsgs.some((m) =>
    /pageerror|\[error\]/i.test(m),
  );
  console.log(JSON.stringify(result, null, 2));
}).catch((e) => {
  console.error("FAILED", e);
  process.exit(1);
});
