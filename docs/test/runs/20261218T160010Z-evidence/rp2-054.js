// Case 054 / 001.002_edit-a-share-ui (embedded ShareEditForm path)
const fs = require("fs");
const { withPage, EVIDENCE } = require("./rp2-browser");
const SHARE = process.env.EDIT_SHARE;

function elideSharesFrame(f) {
  const m = f.match(/(event: shares\ndata: )(\[[\s\S]*)$/);
  if (!m) return f.slice(0, 400);
  try {
    const arr = JSON.parse(m[2]);
    return (
      m[1] +
      JSON.stringify(
        arr.map((s) => ({
          name: s.name,
          usage: s.usage,
          subfolder: s.subfolder,
          guest_ok: s.guest_ok,
        })),
      )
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
  await page.locator('[role="treeitem"]', { hasText: SHARE }).last().click();
  await page.waitForTimeout(1500);
  await page.screenshot({ path: `${EVIDENCE}/rp2-054-details-before.png` });
  result.details_before = (await page.locator("body").innerText())
    .match(/Share Configuration[\s\S]{0,200}/)?.[0]
    ?.replace(/\n+/g, " | ");

  // pencil toggles embedded ShareEditForm
  const pencil = page
    .locator('button:has(svg[data-testid="EditIcon"])')
    .first();
  result.checks.edit_button_found = (await pencil.count()) > 0;
  await pencil.click();
  await page.waitForTimeout(1500);
  result.checks.inline_form_shown =
    (await page.getByRole("button", { name: "APPLY" }).count()) > 0;
  const nameField = page.locator('input[name="name"]');
  result.name_input_value = await nameField.inputValue().catch(() => null);
  result.checks.form_populated_name = result.name_input_value === SHARE;

  // usage none -> media
  const comboInfo = [];
  let usageCombo = null;
  for (const c of await page.locator('[role="combobox"]').all()) {
    if (!(await c.isVisible())) continue;
    const lab = await c.getAttribute("aria-labelledby");
    const labelText = lab
      ? await page
          .locator(`[id="${lab}"]`)
          .innerText()
          .catch(() => "")
      : "";
    const txt = (await c.innerText().catch(() => "")).trim();
    comboInfo.push({ lab, labelText, txt });
    if (/usage/i.test(labelText)) usageCombo = c;
  }
  result.combos = comboInfo;
  if (!usageCombo)
    throw new Error("usage combobox not found: " + JSON.stringify(comboInfo));
  result.checks.usage_before = (await usageCombo.innerText()).trim();
  await usageCombo.click();
  await page.waitForTimeout(500);
  await page
    .locator('[role="option"]', { hasText: /^media$/i })
    .first()
    .click();
  await page.waitForTimeout(500);
  await page.screenshot({ path: `${EVIDENCE}/rp2-054-form-media.png` });

  await page.getByRole("button", { name: "APPLY" }).click();

  let toast = "";
  try {
    const alert = page
      .locator('[role="alert"], .MuiSnackbar-root, .MuiAlert-root')
      .filter({ hasText: /modified successfully/i })
      .first();
    await alert.waitFor({ state: "visible", timeout: 20000 });
    toast = (await alert.innerText()).trim();
  } catch (e) {
    toast = `NO TOAST (${e.message.split("\n")[0]})`;
  }
  result.toast = toast;
  result.checks.toast_ok = /modified successfully/i.test(toast);
  await page.waitForTimeout(2500);
  const treeText = await page
    .locator('[role="tree"]')
    .innerText()
    .catch(() => "");
  result.tree = treeText.replace(/\n+/g, " | ").slice(0, 600);
  result.checks.tree_moved_to_media = /Media Shares \(1\)/.test(treeText);
  const bodyText = await page
    .locator("body")
    .innerText()
    .catch(() => "");
  result.checks.details_usage_media = /Usage:\s*media/i.test(bodyText);
  await page.screenshot({ path: `${EVIDENCE}/rp2-054-001.002-ui-after.png` });

  const sharesFrames = wsFrames.filter((f) => /event: shares/.test(f));
  fs.writeFileSync(
    `${EVIDENCE}/rp2-054-ws-shares-event.log`,
    sharesFrames.map(elideSharesFrame).join("\n---\n") || "NO shares frames",
  );
  result.ws_shares_frames = sharesFrames.length;
  result.checks.ws_share_event = sharesFrames.some(
    (f) => f.includes(SHARE) && f.includes('"usage":"media"'),
  );
  result.network = network;
  result.checks.put_ok = network.some(
    (n) => /^PUT .*\/api\/share\//.test(n) && /-> 200/.test(n),
  );
  fs.writeFileSync(`${EVIDENCE}/rp2-054-network.log`, network.join("\n"));
  fs.writeFileSync(`${EVIDENCE}/rp2-054-console.log`, consoleMsgs.join("\n"));
  result.checks.console_no_uncaught = !consoleMsgs.some((m) =>
    /pageerror|\[error\]/i.test(m),
  );
  console.log(JSON.stringify(result, null, 2));
}).catch((e) => {
  console.error("FAILED", e);
  process.exit(1);
});
