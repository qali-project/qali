import AxeBuilder from "@axe-core/playwright";
import { expect, test } from "@playwright/test";
import { setupToken } from "./setup";
import { Authenticator } from "./totp";

test("encrypted case evidence survives edits, unlink and historical restore", async ({
  page,
}, info) => {
  test.setTimeout(120_000);
  await page.goto("/");
  await page.getByLabel("Setup token").fill(setupToken(info));
  await page.getByLabel("Email").fill("evidence-owner@example.org");
  await page.getByLabel("Your name").fill("Evidence Owner");
  await page.getByLabel("Workspace name").fill("Evidence QA");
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
  await page.getByLabel("Code", { exact: true }).fill("EVID");
  await page.getByLabel("Name", { exact: true }).fill("Evidence project");
  await page.getByRole("button", { name: "Create project" }).click();
  await page.getByRole("link", { name: "Open repository EVID" }).click();
  await page.getByRole("button", { name: "New case" }).click();
  await page.getByLabel("Case title").fill("Evidence case");
  await page.getByRole("button", { name: "Save case" }).click();
  await expect(page.getByText("EVID-1", { exact: true })).toBeVisible();
  const evidence = Buffer.from("Private case evidence for the attachment smoke.\n");
  await page
    .getByLabel("Attachment file")
    .setInputFiles({ name: "evidence.txt", mimeType: "text/plain", buffer: evidence });
  await page.getByRole("button", { name: "Upload attachment" }).click();
  await expect(page.getByText("Version 2", { exact: true })).toBeVisible();
  const downloaded = page.waitForEvent("download");
  await page.getByRole("button", { name: "Download evidence.txt", exact: true }).click();
  const file = await downloaded;
  expect(file.suggestedFilename()).toBe("evidence.txt");
  const stream = await file.createReadStream();
  const chunks: Buffer[] = [];
  for await (const chunk of stream) {
    if (!(chunk instanceof Uint8Array)) throw new Error("invalid download stream chunk");
    chunks.push(Buffer.from(chunk));
  }
  expect(Buffer.concat(chunks)).toEqual(evidence);
  await page.getByLabel("Case title").fill("Evidence edited");
  await expect(
    page.getByRole("button", { name: "Remove evidence.txt", exact: true }),
  ).toBeDisabled();
  await page.getByRole("button", { name: "Save case" }).click();
  await expect(page.getByText("Version 3", { exact: true })).toBeVisible();
  await expect(
    page.getByRole("button", { name: "Download evidence.txt", exact: true }),
  ).toBeVisible();
  await page.getByRole("button", { name: "Remove evidence.txt", exact: true }).click();
  await expect(page.getByText("Version 4", { exact: true })).toBeVisible();
  await expect(page.getByText("No attachments.", { exact: true })).toBeVisible();
  await page.getByRole("button", { name: "History", exact: true }).click();
  await page.getByRole("button", { name: "Restore version 2", exact: true }).click();
  await expect(page.getByText("Version 5", { exact: true })).toBeVisible();
  await expect(page.getByLabel("Case title")).toHaveValue("Evidence case");
  await expect(
    page.getByRole("button", { name: "Download evidence.txt", exact: true }),
  ).toBeVisible();
  expect(
    (await new AxeBuilder({ page }).withTags(["wcag2a", "wcag2aa", "wcag22aa"]).analyze())
      .violations,
  ).toEqual([]);
});
