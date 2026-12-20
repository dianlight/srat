// Case 060 / 001.008_internal-share-edit-no-delete-ui
const fs = require("fs");
const { withPage, EVIDENCE } = require("./rp2-browser");
const NI_SHARE = process.env.NI_SHARE;

const rowFor = (page, name) =>
  page
    .locator(`p[aria-label="${name}"]`)
    .locator('xpath=ancestor::li[@role="treeitem"][1]');

withPage(async (page, { consoleMsgs, wsFrames }) => {
  const result = { non_internal_share: NI_SHARE, checks: {} };
  await page.goto("http://localhost:3080/", {
    waitUntil: "networkidle",
    timeout: 60000,
  });
  await page.click("#full-width-tab-2");
  await page.waitForTimeout(1500);

  const countActions = async () => ({
    delete: await page.getByRole("button", { name: "DELETE" }).count(),
    apply: await page.getByRole("button", { name: "APPLY" }).count(),
  });

  // ---- internal share (config) ----
  await page
    .locator('[role="treeitem"]', { hasText: "Internal Shares" })
    .first()
    .click();
  await page.waitForTimeout(800);
  await rowFor(page, "config").click();
  await page.waitForTimeout(1200);
  await page.locator('button:has(svg[data-testid="EditIcon"])').first().click();
  await page.waitForTimeout(1200);
  result.internal_actions = await countActions();
  result.checks.internal_no_delete = result.internal_actions.delete === 0;
  result.checks.internal_has_apply = result.internal_actions.apply === 1;
  await page.screenshot({
    path: `${EVIDENCE}/rp2-060-internal-config-edit.png`,
  });

  // ---- non-internal share ----
  const noneGroup = page
    .locator('[role="treeitem"]', { hasText: "None Shares" })
    .first();
  if (await noneGroup.count()) await noneGroup.click();
  await page.waitForTimeout(600);
  await rowFor(page, NI_SHARE).click();
  await page.waitForTimeout(1200);
  await page.locator('button:has(svg[data-testid="EditIcon"])').first().click();
  await page.waitForTimeout(1200);
  result.non_internal_actions = await countActions();
  result.checks.non_internal_has_delete =
    result.non_internal_actions.delete === 1;
  result.checks.non_internal_has_apply =
    result.non_internal_actions.apply === 1;
  await page.screenshot({
    path: `${EVIDENCE}/rp2-060-noninternal-scratch-edit.png`,
  });

  // usage values from backend
  const shares = await page.evaluate(async () =>
    (await fetch("http://192.168.0.68:3000/api/shares")).json(),
  );
  result.usages = Object.fromEntries(
    shares
      .filter((s) => ["config", NI_SHARE].includes(s.name))
      .map((s) => [s.name, s.usage]),
  );
  result.checks.usages_ok =
    result.usages.config === "internal" &&
    result.usages[NI_SHARE] !== "internal";
  result.ws_frames = wsFrames.length;
  result.checks.console_no_uncaught = !consoleMsgs.some((m) =>
    /pageerror|\[error\]/i.test(m),
  );
  fs.writeFileSync(`${EVIDENCE}/rp2-060-console.log`, consoleMsgs.join("\n"));
  fs.writeFileSync(
    `${EVIDENCE}/rp2-060-usages.json`,
    JSON.stringify(result.usages, null, 2),
  );
  console.log(JSON.stringify(result, null, 2));
}).catch((e) => {
  console.error("FAILED", e);
  process.exit(1);
});
