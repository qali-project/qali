import AxeBuilder from "@axe-core/playwright";
import { expect, request, test } from "@playwright/test";
import type { components } from "../src/generated/api";
import { setupToken } from "./setup";
import { Authenticator } from "./totp";

test("project, nested suite, case editing, immutable history, search and restore", async ({
  page,
  browser,
}, info) => {
  test.setTimeout(180_000);
  await page.goto("/");
  await page.getByLabel("Setup token").fill(setupToken(info));
  await page.getByLabel("Email").fill("owner@example.org");
  await page.getByLabel("Your name").fill("Repository Owner");
  await page.getByLabel("Workspace name").fill("Repository QA");
  await page.getByLabel("Password").fill("correct horse battery staple");
  await page.getByRole("button", { name: "Create owner account" }).click();
  await page.getByRole("button", { name: "Set up authenticator app" }).click();
  const secret = (await page.getByTestId("totp-secret").textContent())?.trim() ?? "";
  const auth = new Authenticator(secret);
  await page.getByLabel("Authentication code", { exact: true }).fill(await auth.next());
  await page.getByRole("button", { name: "Confirm" }).click();
  await page.getByRole("button", { name: "I saved my recovery codes" }).click();
  await page
    .getByRole("navigation", { name: "Main" })
    .getByRole("link", { name: "Projects" })
    .click();
  await page.getByLabel("Code", { exact: true }).fill("WEB");
  await page.getByLabel("Name", { exact: true }).fill("Web application");
  await page.getByRole("button", { name: "Create project" }).click();
  await page.getByRole("link", { name: "Open repository WEB" }).click();
  await expect(page.getByRole("heading", { name: "Web application" })).toBeVisible();
  await page.getByLabel("Suite name", { exact: true }).fill("Authentication");
  await page.getByRole("button", { name: "Create suite" }).click();
  await page.getByRole("button", { name: "Select suite Authentication" }).click();
  await page.getByLabel("Suite name", { exact: true }).fill("Password login");
  await page.getByRole("button", { name: "Create suite" }).click();
  await page.getByRole("button", { name: "Select suite Password login" }).click();
  await page.getByRole("button", { name: "New case" }).click();
  await page.getByLabel("Case title").fill("Login succeeds");
  await page.getByLabel("Action 1").fill("Open sign-in form");
  await page.getByLabel("Expected result 1").fill("Form appears");
  await page.getByLabel("Tags").fill("login, smoke");
  await page.getByRole("button", { name: "Save case" }).click();
  await expect(page.getByText("WEB-1", { exact: true })).toBeVisible();
  await page.getByRole("button", { name: "Plans and runs" }).click();
  const toggle = page.getByRole("button", { name: "Integrations", exact: true });
  await toggle.press("Enter");
  const integration = page.getByRole("region", { name: "Project integrations" });
  await integration.getByLabel("Webhook HTTPS URL").fill("https://hooks.example.org/events");
  await integration.getByLabel("Signing secret").fill(crypto.randomUUID());
  await integration.getByRole("button", { name: "Install integration" }).press("Enter");
  await expect(integration.getByText(/hooks.example.org/)).toBeVisible();
  expect(
    (
      await new AxeBuilder({ page })
        .include('[aria-label="Project integrations"]')
        .withTags(["wcag2a", "wcag2aa", "wcag22aa"])
        .analyze()
    ).violations,
  ).toEqual([]);
  await integration.getByRole("button", { name: "Rotate webhook secret" }).click();
  await integration.getByLabel("Signing secret").fill(crypto.randomUUID());
  await integration.getByRole("button", { name: "Confirm rotation" }).click();
  await expect(integration.getByRole("button", { name: "Install integration" })).toBeVisible();
  await integration.getByRole("button", { name: "Remove webhook" }).click();
  await integration.getByRole("button", { name: "Confirm removal" }).press("Enter");
  await expect(integration.getByText("No integrations installed.")).toBeVisible();
  await toggle.click();
  const runs = page.getByRole("region", { name: "Test runs" });
  await runs.getByRole("button", { name: "Automation", exact: true }).click();
  await runs.getByLabel("Credential name").fill("Nightly");
  await runs.getByRole("button", { name: "Issue CI token" }).press("Enter");
  const issued = runs.getByLabel("One-time CI token");
  await expect(issued).toHaveValue(/^qali_ci_[a-z2-7]{16}_[A-Za-z0-9_-]{43}$/);
  const machine = await request.newContext({
    baseURL: new URL(page.url()).origin,
    extraHTTPHeaders: { Authorization: "Bearer " + (await issued.inputValue()) },
  });
  const started = await machine.post("/api/v1/automation/runs", {
    headers: { "Idempotency-Key": "browser-start" },
    data: { name: "Published suite" },
  });
  expect(started.status()).toBe(201);
  const run = (await started.json()) as components["schemas"]["AutomationRun"];
  if (!run.runUrl) throw new Error("Missing automation run URL");
  const posted = await machine.post(`/api/v1/automation/runs/${run.id}/results`, {
    headers: { "Idempotency-Key": "browser-results" },
    data: { results: [{ name: "Published check", status: "passed", durationMs: 12 }] },
  });
  expect(posted.status()).toBe(200);
  await machine.dispose();
  const linked = await page.context().newPage();
  await linked.goto(run.runUrl);
  await expect(linked.getByText(/Published check.*Unmatched/)).toBeVisible();
  await linked.getByRole("button", { name: "Reports", exact: true }).press("Enter");
  const automated = linked.getByRole("region", { name: "Run reports" });
  await automated.getByLabel("Run source").selectOption("automated");
  await expect(automated.getByText("Published suite")).toBeVisible();
  await expect(automated.getByText(/Manual 0 · Automated 1/)).toBeVisible();
  await expect(automated.getByText(/Duration 12 ms/)).toBeVisible();
  await expect(automated.getByText(/Pass rate 100.0%/)).toBeVisible();
  const downloaded = linked.waitForEvent("download");
  await automated.getByRole("button", { name: "Export page as CSV" }).press("Enter");
  expect((await downloaded).suggestedFilename()).toBe("run-reports-1.csv");
  await linked.close();
  await runs.getByRole("button", { name: "Hide token" }).press("Enter");
  await expect(issued).toHaveCount(0);
  await runs.getByRole("button", { name: "Rotate Nightly" }).press("Enter");
  await runs.getByRole("button", { name: "Confirm rotation" }).press("Enter");
  await expect(issued).toBeVisible();
  await runs.getByRole("button", { name: "Hide token" }).press("Enter");
  await runs.getByRole("button", { name: "Revoke Nightly" }).press("Enter");
  await runs.getByRole("button", { name: "Confirm revocation" }).press("Enter");
  await expect(runs.getByText("No active CI credentials.")).toBeVisible();
  await runs.getByRole("button", { name: "Automation", exact: true }).click();
  await runs.getByLabel("Select WEB-1 Login succeeds").check();
  await runs.getByLabel("Plan name").fill("Login checks");
  await runs.getByRole("button", { name: "Save plan" }).click();
  await expect(runs.getByLabel("Saved plan")).toHaveValue(/.+/);
  await runs.getByLabel("Environment name").fill("Staging");
  await runs.getByRole("button", { name: "Save environment" }).click();
  await expect(runs.getByLabel("Environment", { exact: true })).toHaveValue(/.+/);
  await runs.getByLabel("Assign all cases").selectOption({ label: "Repository Owner" });
  await runs.getByLabel("Run name").fill("Release checks");
  await runs.getByRole("button", { name: "Create configured run" }).click();
  await expect(runs.getByText("WEB-1 · v1 · Login succeeds")).toBeVisible();
  await expect(runs.getByText("Assigned to Repository Owner")).toBeVisible();
  await runs.getByRole("button", { name: "Start run" }).click();
  await expect(runs.getByRole("button", { name: "Pause run" })).toBeVisible();
  await page.getByRole("button", { name: "Plans and runs" }).click();
  await page.getByLabel("Case title").fill("Secure login succeeds");
  await page.getByRole("button", { name: "Add step" }).click();
  await page.getByLabel("Action 2").fill("Submit credentials");
  await page.getByLabel("Expected result 2").fill("Account opens");
  await page.getByRole("button", { name: "Save case" }).click();
  await expect(page.getByText("Version 2", { exact: true })).toBeVisible();
  await page.getByRole("button", { name: "History" }).click();
  await expect(page.getByRole("heading", { name: "Revision history" })).toBeVisible();
  await expect(page.getByText("Version 1 · create")).toBeVisible();
  await expect(page.getByText("Version 2 · update")).toBeVisible();
  await page.getByRole("button", { name: "Close history" }).click();
  await page.getByLabel("Search cases").fill("secure");
  await page.getByLabel("Search cases").press("Enter");
  await expect(
    page.getByRole("button", { name: "Open case WEB-1 Secure login succeeds" }),
  ).toBeVisible();
  await page.getByRole("button", { name: "Delete case" }).click();
  await page.getByRole("button", { name: "Plans and runs" }).click();
  await runs.getByRole("button", { name: "Open run Release checks" }).click();
  await expect(runs.getByText("WEB-1 · v1 · Login succeeds")).toBeVisible();
  await expect(runs.getByText("Assigned to Repository Owner")).toBeVisible();
  await runs.getByText("WEB-1 · v1 · Login succeeds").click();
  await expect(runs.getByText("Open sign-in form")).toBeVisible();
  const runAccessibility = await new AxeBuilder({ page })
    .include(".run-panel")
    .withTags(["wcag2a", "wcag2aa", "wcag22aa"])
    .analyze();
  expect(runAccessibility.violations).toEqual([]);
  await page.getByRole("button", { name: "Plans and runs" }).click();
  await page.getByLabel("Deleted cases").check();
  await page.getByRole("button", { name: "Open case WEB-1 Secure login succeeds" }).click();
  await page.getByRole("button", { name: "Restore case", exact: true }).click();
  await page.getByLabel("Deleted cases").uncheck();
  await page.getByRole("button", { name: "Open case WEB-1 Secure login succeeds" }).click();
  await expect(page.getByLabel("Action 2")).toHaveValue("Submit credentials");
  const results = await new AxeBuilder({ page })
    .withTags(["wcag2a", "wcag2aa", "wcag22aa"])
    .analyze();
  expect(results.violations).toEqual([]);
  await page.getByRole("button", { name: "Close case" }).click();
  await page.getByRole("button", { name: "Project settings", exact: true }).click();
  await page.getByRole("button", { name: "Archive project", exact: true }).click();
  await expect(page.getByText(/Archived — repository is read-only/)).toBeVisible();
  await expect(page.getByRole("button", { name: "New case" })).toHaveCount(0);
  await page.getByRole("button", { name: "Unarchive project", exact: true }).click();
  await page.getByText("Delete project", { exact: true }).click();
  await page.getByRole("button", { name: "Confirm project deletion" }).click();
  await expect(page.getByRole("heading", { name: "Projects", exact: true })).toBeVisible();
  await page.getByLabel("Deleted projects").check();
  await page.getByRole("button", { name: "Restore project WEB" }).click();
  await expect(page.getByText("No deleted projects.")).toBeVisible();
  await page.getByLabel("Deleted projects").uncheck();
  await page.getByRole("link", { name: "Open repository WEB" }).click();
  await expect(page.getByRole("heading", { name: "Web application" })).toBeVisible();

  await page
    .getByRole("navigation", { name: "Main" })
    .getByRole("link", { name: "Projects" })
    .click();
  await page.getByLabel("Code", { exact: true }).fill("MAN");
  await page.getByLabel("Name", { exact: true }).fill("Manual execution");
  await page.getByLabel("Visibility").selectOption("public");
  await page.getByRole("button", { name: "Create project" }).click();
  await expect(page.getByRole("link", { name: "Open repository MAN" })).toBeVisible();
  await page
    .getByRole("navigation", { name: "Main" })
    .getByRole("link", { name: "Members" })
    .click();
  await page.getByLabel("Email").fill("runner@example.org");
  await expect(page.getByLabel("Role", { exact: true })).toHaveValue("tester");
  await page.getByRole("button", { name: "Create invitation" }).click();
  const context = await browser.newContext();
  const runner = await context.newPage();
  await runner.goto(await page.getByLabel("Invitation link").inputValue());
  await runner.getByLabel("Your name").fill("Manual Tester");
  await runner.getByLabel("Password").fill("tester passphrase 2026");
  await runner.getByLabel("Password").press("Enter");
  await runner
    .getByRole("navigation", { name: "Main" })
    .getByRole("link", { name: "Projects" })
    .press("Enter");
  await runner.getByRole("link", { name: "Open repository MAN" }).press("Enter");
  for (const title of ["Checkout", "Payment", "Receipt"]) {
    await runner.getByRole("button", { name: "New case" }).press("Enter");
    await runner.getByLabel("Case title").fill(title);
    await runner.getByLabel("Action 1").fill("Open " + title);
    await runner.getByLabel("Expected result 1").fill("Page opens");
    await runner.getByRole("button", { name: "Save case" }).press("Enter");
    await expect(runner.getByText("Version 1", { exact: true })).toBeVisible();
    await runner.getByRole("button", { name: "Close case" }).press("Enter");
  }
  await runner.getByRole("button", { name: "Plans and runs" }).press("Enter");
  await expect(runner.getByRole("button", { name: "Integrations", exact: true })).toHaveCount(0);
  await expect(runner.getByRole("button", { name: "MCP access" })).toHaveCount(0);
  const panel = runner.getByRole("region", { name: "Test runs" });
  await panel.getByRole("button", { name: "Automation", exact: true }).press("Enter");
  await expect(panel.getByText("No automation runs yet.")).toBeVisible();
  await expect(panel.getByLabel("Credential name")).toHaveCount(0);
  await panel.getByRole("button", { name: "Automation", exact: true }).press("Enter");
  for (const n of [1, 2, 3]) await panel.getByLabel("Select MAN-" + n).press("Space");
  const activate = async (name: string) => {
    const action = panel.getByRole("button", { name, exact: true });
    await expect(action).toBeEnabled();
    await action.press("Enter");
  };
  await activate("Start express run");
  await expect(panel.getByText(/0 of 3 executed/)).toBeVisible();
  for (const [index, status] of ["passed", "failed", "blocked"].entries()) {
    const id = "MAN-" + (index + 1);
    await panel.getByText(new RegExp("^" + id + " · v1")).press("Enter");
    const area = panel.getByRole("group", { name: "Execute " + id, exact: true });
    await area.getByLabel("Step 1 result").press(status.charAt(0));
    await runner.keyboard.press("Tab");
    await expect(area.getByLabel("Step 1 comment")).toBeFocused();
    await runner.keyboard.type("Observed " + status);
    await expect(area.getByLabel("Overall result")).toHaveValue(status);
    await area.getByLabel("Duration (ms)").fill("200");
    await area.getByRole("button", { name: "Save result" }).press("Enter");
    await expect(panel.getByText(new RegExp(index + 1 + " of 3 executed"))).toBeVisible();
    if (status === "failed") {
      const history = panel.getByRole("group", { name: "History " + id, exact: true });
      await history.getByLabel("Evidence file").setInputFiles({
        name: "failure.txt",
        mimeType: "text/plain",
        buffer: Buffer.from("payment unavailable"),
      });
      await history.getByRole("button", { name: "Attach evidence" }).press("Enter");
      await expect(history.getByRole("button", { name: "Download failure.txt" })).toBeVisible();
      await history.getByLabel("Defect title").fill("Cannot pay");
      await history.getByRole("button", { name: "File defect" }).press("Enter");
      await expect(history.getByText("Cannot pay · open")).toBeVisible();
      await activate("Pause run");
      await activate("Resume run");
      await expect(panel.getByRole("button", { name: "Pause run" })).toBeEnabled();
      await expect(history.getByText("Cannot pay · open")).toBeVisible();
    }
  }
  expect(
    (
      await new AxeBuilder({ page: runner })
        .include(".run-panel")
        .withTags(["wcag2a", "wcag2aa", "wcag22aa"])
        .analyze()
    ).violations,
  ).toEqual([]);
  const retry = panel.getByRole("group", { name: "Execute MAN-2", exact: true });
  await retry.getByLabel("Step 1 result").press("p");
  await retry.getByLabel("Duration (ms)").fill("50");
  await retry.getByRole("button", { name: "Save result" }).press("Enter");
  await expect(panel.getByText(/3 of 3 executed · 100.0% · 450 ms/)).toBeVisible();
  const previous = panel.getByRole("group", { name: "History MAN-2", exact: true });
  await expect(previous.getByText(/Attempt 2 · passed/)).toBeVisible();
  await previous.getByRole("button", { name: "Previous attempt" }).press("Enter");
  await expect(previous.getByText(/Attempt 1 · failed/)).toBeVisible();
  await previous.getByRole("button", { name: "Resolve defect" }).press("Enter");
  await expect(previous.getByText("Cannot pay · resolved")).toBeVisible();
  await expect(previous.getByRole("button", { name: "Download failure.txt" })).toBeVisible();
  await activate("Complete run");
  await expect(panel.getByText("completed · express", { exact: true })).toBeVisible();
  await expect(panel.getByRole("button", { name: "Save result" })).toHaveCount(0);
  await runner.getByRole("button", { name: "Reports", exact: true }).press("Enter");
  const manual = runner.getByRole("region", { name: "Run reports" });
  await manual.getByLabel("Run state").selectOption("completed");
  await expect(manual.getByText(/Pass rate 66.7%/)).toBeVisible();
  await expect(manual.getByText(/Passed 2 · Failed 0 · Blocked 1/)).toBeVisible();
  await expect(manual.getByText(/Manual 3 · Automated 0 · Retries 1 · Defects 1/)).toBeVisible();
  await expect(manual.getByText(/Duration 450 ms/)).toBeVisible();
  expect(
    (
      await new AxeBuilder({ page: runner })
        .include('[aria-label="Run reports"]')
        .withTags(["wcag2a", "wcag2aa", "wcag22aa"])
        .analyze()
    ).violations,
  ).toEqual([]);
  await manual.getByLabel("Run source").selectOption("automated");
  await expect(manual.getByText("No matching runs.")).toBeVisible();
  await context.close();
  await page
    .getByRole("navigation", { name: "Main" })
    .getByRole("link", { name: "Projects" })
    .click();
  await page.getByRole("link", { name: "Open repository MAN" }).click();
  await page.getByRole("button", { name: "Plans and runs" }).click();
  await runs.getByRole("button", { name: "Automation", exact: true }).click();
  await runs.getByLabel("Credential name").fill("Release checks");
  await runs.getByRole("button", { name: "Issue CI token" }).click();
  await expect(issued).toHaveValue(/^qali_ci_/);
  const ci = await request.newContext({
    baseURL: new URL(page.url()).origin,
    extraHTTPHeaders: { Authorization: "Bearer " + (await issued.inputValue()) },
  });
  const start = await ci.post("/api/v1/automation/runs", {
    headers: { "Idempotency-Key": "release-start" },
    data: { name: "Release checks" },
  });
  expect(start.status()).toBe(201);
  const release = (await start.json()) as components["schemas"]["AutomationRun"];
  expect(
    (
      await ci.post(`/api/v1/automation/runs/${release.id}/results`, {
        headers: { "Idempotency-Key": "release-results" },
        data: { results: [{ name: "Payment check", status: "passed", durationMs: 15 }] },
      })
    ).status(),
  ).toBe(200);
  await ci.dispose();
  await page.getByRole("button", { name: "Reports", exact: true }).click();
  await expect(
    page
      .getByRole("region", { name: "Run reports" })
      .getByText(/Release checks/)
      .first(),
  ).toBeVisible();
  await toggle.click();
  await integration.getByLabel("Webhook HTTPS URL").fill("https://hooks.example.invalid/events");
  await integration.getByLabel("Signing secret").fill(crypto.randomUUID());
  await integration.getByRole("button", { name: "Install integration" }).click();
  await expect(integration.getByText(/hooks.example.invalid/)).toBeVisible();
  await page.getByRole("button", { name: "MCP access" }).press("Enter");
  const access = page.getByRole("region", { name: "Read-only MCP" });
  await access.getByLabel("Token name").fill("Review");
  await access.getByRole("button", { name: "Issue MCP token" }).press("Enter");
  const bearer = access.getByLabel("One-time MCP token");
  await expect(bearer).toHaveValue(/^qali_mcp_/);
  const reader = await request.newContext({
    baseURL: new URL(page.url()).origin,
    extraHTTPHeaders: { Authorization: "Bearer " + (await bearer.inputValue()) },
  });
  const read = () =>
    reader.post("/mcp", {
      data: {
        jsonrpc: "2.0",
        id: 1,
        method: "tools/call",
        params: { name: "defects", arguments: {} },
      },
    });
  const defects = await read();
  expect(defects.status()).toBe(200);
  expect(await defects.text()).toContain("Cannot pay");
  await access.getByRole("button", { name: "Revoke Review" }).click();
  await expect(access.getByText("No active MCP tokens.")).toBeVisible();
  expect((await read()).status()).toBe(401);
  await reader.dispose();
});
