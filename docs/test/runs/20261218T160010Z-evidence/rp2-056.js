// Case 056 / 001.004_shares-legacy-and-history-ui
const fs = require("fs");
const { withPage, EVIDENCE } = require("./rp2-browser");
const MEDIA_SHARE = process.env.MEDIA_SHARE;

const rowFor = (page, name) =>
  page
    .locator(`p[aria-label="${name}"]`)
    .locator('xpath=ancestor::li[@role="treeitem"][1]');

withPage(async (page, { consoleMsgs }) => {
  const result = { media_share: MEDIA_SHARE, checks: {}, parts: {} };

  await page.goto("http://localhost:3080/", {
    waitUntil: "networkidle",
    timeout: 60000,
  });
  await page.evaluate(() => localStorage.clear());
  await page.reload({ waitUntil: "networkidle" });
  await page.click("#full-width-tab-2");
  await page.waitForTimeout(1500);

  // ---------- Part (a): legacy badge ----------
  await page
    .locator('[role="treeitem"]', { hasText: "Internal Shares" })
    .first()
    .click();
  await page.waitForTimeout(1000);
  const legacyRows = {};
  for (const name of ["addons", "addon_configs", "config"]) {
    const row = rowFor(page, name);
    const badge = row.locator('[data-testid="shares-legacy-badge"]');
    legacyRows[name] = {
      row_found: (await row.count()) > 0,
      badge_count: await badge.count(),
      badge_text: (await badge.innerText().catch(() => "")).trim(),
    };
  }
  result.parts.legacy = legacyRows;
  result.checks.legacy_badge_addons =
    legacyRows.addons.badge_count === 1 &&
    /legacy/i.test(legacyRows.addons.badge_text);
  result.checks.legacy_badge_addon_configs =
    legacyRows.addon_configs.badge_count === 1 &&
    /legacy/i.test(legacyRows.addon_configs.badge_text);
  result.checks.legacy_badge_absent_nonlegacy =
    legacyRows.config.badge_count === 0;
  fs.writeFileSync(
    `${EVIDENCE}/rp2-056-legacy-testids.txt`,
    JSON.stringify(legacyRows, null, 2),
  );
  await page.screenshot({ path: `${EVIDENCE}/rp2-056-legacy-badges.png` });

  // ---------- Part (b): localStorage persistence ----------
  const mediaGroup = page
    .locator('[role="treeitem"]', { hasText: "Media Shares" })
    .first();
  if (await mediaGroup.count()) await mediaGroup.click();
  await page.waitForTimeout(600);
  await rowFor(page, MEDIA_SHARE).click();
  await page.waitForTimeout(1000);
  const ls1 = await page.evaluate(() => ({
    selected: localStorage.getItem("shares.selectedShareKey"),
    expanded: localStorage.getItem("shares.expandedGroups"),
  }));
  result.parts.localStorage_before_reload = ls1;
  result.checks.selected_persisted = ls1.selected === MEDIA_SHARE;
  result.checks.expanded_persisted =
    !!ls1.expanded && ls1.expanded.includes("group-internal");

  await page.reload({ waitUntil: "networkidle" });
  await page.click("#full-width-tab-2");
  await page.waitForTimeout(2500);
  const bodyAfterReload = await page.locator("body").innerText();
  const afterReload = {
    internalExpanded: await page
      .locator('[role="treeitem"]', { hasText: "Internal Shares" })
      .first()
      .getAttribute("aria-expanded"),
    mediaExpanded: await page
      .locator('[role="treeitem"]', { hasText: "Media Shares" })
      .first()
      .getAttribute("aria-expanded")
      .catch(() => null),
    selectedInDetails:
      /Share Configuration/.test(bodyAfterReload) &&
      bodyAfterReload.includes(MEDIA_SHARE),
    selectedKey: await page.evaluate(() =>
      localStorage.getItem("shares.selectedShareKey"),
    ),
  };
  result.parts.after_reload = afterReload;
  result.checks.selected_survives_reload =
    afterReload.selectedInDetails && afterReload.selectedKey === MEDIA_SHARE;
  result.checks.expanded_survives_reload =
    afterReload.internalExpanded === "true" &&
    afterReload.mediaExpanded === "true";
  await page.screenshot({ path: `${EVIDENCE}/rp2-056-after-reload.png` });

  // clear selection through the app: selected share disappears from backend data
  result.parts.delete_status = await page.evaluate(
    async (n) =>
      (
        await fetch(`http://192.168.0.68:3000/api/share/${n}`, {
          method: "DELETE",
        })
      ).status,
    MEDIA_SHARE,
  );
  await page.waitForTimeout(4000);
  const ls2 = await page.evaluate(() =>
    localStorage.getItem("shares.selectedShareKey"),
  );
  result.parts.selected_after_clear = ls2;
  result.checks.selection_cleared_on_share_removal = ls2 === null;

  // ---------- Part (c): router history clearing (Volumes -> CREATE SHARE) ----------
  try {
    await page.click("#full-width-tab-1");
    await page.waitForTimeout(2500);
    const items = page.locator('[role="treeitem"]');
    for (let i = 0; i < (await items.count()); i++) {
      if (/partition\(s\)/.test(await items.nth(i).innerText())) {
        await items.nth(i).click({ force: true });
        await page.waitForTimeout(300);
      }
    }
    let found = false;
    for (let i = 0; i < (await items.count()); i++) {
      if (/partition\(s\)/.test(await items.nth(i).innerText())) continue;
      await items.nth(i).click({ force: true });
      await page.waitForTimeout(600);
      if (await page.locator('button[aria-label="create share"]').count()) {
        found = true;
        result.parts.create_share_row = (await items.nth(i).innerText())
          .slice(0, 40)
          .replace(/\n+/g, "/");
        break;
      }
    }
    result.parts.create_share_available = found;
    if (found) {
      await page.locator('button[aria-label="create share"]').first().click();
      await page.waitForTimeout(2000);
      const dlg = page.locator('[role="dialog"]');
      result.parts.dialog_opened = (await dlg.count()) > 0;
      if (result.parts.dialog_opened) {
        result.parts.dialog_title = (
          await dlg
            .locator("h2")
            .first()
            .innerText()
            .catch(() => "")
        ).trim();
        result.parts.dialog_has_name_input =
          (await dlg.locator('input[name="name"]').count()) > 0;
        const hs = await page.evaluate(() => history.state);
        result.parts.history_state_after_open = JSON.stringify(hs);
        result.checks.history_state_cleared =
          hs &&
          typeof hs === "object" &&
          JSON.stringify(hs.usr ?? null) === "{}";
        await page.screenshot({
          path: `${EVIDENCE}/rp2-056-create-dialog.png`,
        });
        await dlg.getByRole("button", { name: /CANCEL/i }).click();
        await page.waitForTimeout(1000);
        result.parts.history_state_after_cancel = await page.evaluate(() =>
          JSON.stringify(history.state),
        );
        await page.reload({ waitUntil: "networkidle" });
        await page.waitForTimeout(2500);
        result.checks.dialog_not_reopened_after_reload =
          (await page.locator('[role="dialog"]').count()) === 0;
      }
    }
  } catch (e) {
    result.parts.part_c_error = e.message.split("\n")[0];
  }

  fs.writeFileSync(
    `${EVIDENCE}/rp2-056-history-state.txt`,
    JSON.stringify(result.parts, null, 2),
  );
  fs.writeFileSync(
    `${EVIDENCE}/rp2-056-localstorage.txt`,
    JSON.stringify(
      { before_reload: ls1, after_reload: afterReload, after_clear: ls2 },
      null,
      2,
    ),
  );

  result.checks.console_no_uncaught = !consoleMsgs.some((m) =>
    /pageerror|\[error\]/i.test(m),
  );
  fs.writeFileSync(`${EVIDENCE}/rp2-056-console.log`, consoleMsgs.join("\n"));
  console.log(JSON.stringify(result, null, 2));
}).catch((e) => {
  console.error("FAILED", e);
  process.exit(1);
});
