import AxeBuilder from "@axe-core/playwright";
import { expect, test } from "@playwright/test";
import { setupToken } from "./setup";
import { Authenticator } from "./totp";

test("project, nested suite, case editing, immutable history, search and restore", async ({
  page,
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
  const runs = page.getByRole("region", { name: "Test runs" });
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
});
