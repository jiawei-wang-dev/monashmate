import { expect, test, type Page } from "@playwright/test";
import type { Dashboard, Document, User } from "../src/lib/api";

// Browser interaction/API-contract fixtures only. These do not establish model
// quality or replace the separate real MySQL/Redis/Elasticsearch integration job.
const department = { _id: "student-services", name: "Student Services" };
const otherDepartment = { _id: "campus-safety", name: "Campus Safety" };
const policy: Document = {
  _id: "policy-1", dept_id: department._id, title: "Academic Transcripts",
  doc_type: "md", status: "published", effective_version: "1.0", version: "1.0",
  source: { file_name: "transcripts.md", uploaded_by: "admin", uploaded_at: "2026-11-17T00:00:00Z" },
};
function user(role: User["campus_role"]): User {
  return { id: role, username: role, name: "Browser Test", role: role === "student" ? "student" : "admin",
    campus_role: role, department_ids: [department._id], global_scope: role === "system_admin", dept_id: department._id };
}
const dashboard: Dashboard = {
  loop_phase_global: "observe", loop_enabled: false, thresholds: {},
  departments: [department, otherDepartment].map(d => ({ ...d, doc_count: 1, chunk_count: 2, skill_count: 0, conflict_count: 0 })),
  skills: [], hooks: [], rules: [], feedback: { total: 0, up: 0, down: 0, adoption_rate: 0 },
  trace_count: 0, pending_review_count: 0, test_question_count: 0,
  loop_activity: { feedback: [{ id: "feedback-1", title: "Missing transcript instructions", status: "not_helpful", detail: "Answer issue" }], replays: [], candidates: [{ id: "candidate-1", title: "Excerpt strategy", status: "review_ready", detail: "Latest run failed" }] },
};
async function fixture(page: Page, currentUser: User) {
  const unexpected: string[] = [];
  const methods: string[] = [];
  let authenticated = false;
  await page.route("**/api/v1/**", async route => {
    const req = route.request(), url = new URL(req.url()), path = url.pathname;
    let data: unknown;
    let status = 200;
    if (path === "/api/v1/auth/me") { data = authenticated ? currentUser : null; status = authenticated ? 200 : 401; }
    else if (path === "/api/v1/auth/login") { authenticated = true; data = { token: "browser-contract-token", user: currentUser }; }
    else if (path === "/api/v1/departments") data = [department, otherDepartment];
    else if (path === "/api/v1/admin/dashboard") data = dashboard;
    else if (path === "/api/v1/admin/candidates") data = [];
    else if (path === "/api/v1/admin/learning/feedback/feedback-1") data = { feedback: { type: "not_helpful", comment: "Please include digital ordering." }, classification: "answer", trace: { start: { query: "How do I order a transcript?" }, outcome: "answered", snapshot: { finalize: { answer: "Previous answer.", evidence_ids: ["E1"] } } } };
    else if (path === "/api/v1/admin/learning/actions") data = { saved: true };
    else if (path === "/api/v1/admin/learning/candidates/candidate-1") data = { candidate: { id: "candidate-1", description: "Excerpt strategy", configuration_ref: "campus:evidence-excerpts-v1", status: "review_ready" }, release_eligible: false, job: { id: "job-1", status: "failed", attempts: 1, error_code: "regression_failed" }, run: { id: "run-1", suite_name: "campus-release-v2", status: "completed", passed: false, total_cases: 11, improvements: 0, regressions: 1 }, results: [] };
    else if (path === "/api/v1/documents") data = [policy, { ...policy, _id: "policy-2", dept_id: otherDepartment._id, title: "Campus Emergency", source: { ...policy.source!, file_name: "emergency.md" } }];
    else if (path === "/api/v1/documents/policy-1/versions") data = [{ id: "v1", document_id: policy._id, version: "1.0", status: "active", source_filename: "transcripts.md", chunk_count: 2, effective_at: null, expires_at: null }];
    else if (path === "/api/v1/chat/sessions") data = [];
    else if (path === "/api/v1/chat" && req.method() === "POST") {
      data = { session_id: "contract-session", answer: "Order your official academic transcript. [E1]", citations: [{ doc_id: policy._id, doc_title: policy.title, dept_id: department._id, chunk_index: 0, section_path: [], snippet: "Order a transcript online.", source_url: "https://www.monash.edu/students/admin/assessments/results/transcripts" }], dept_ids: [department._id], confidence: 1, intent_type: "policy", verification: { passed: true, score: 1, issues: [] }, retrieved_count: 1 };
    } else { unexpected.push(`${req.method()} ${path}`); status = 501; data = null; }
    methods.push(`${req.method()} ${path}`);
    await route.fulfill({ status, contentType: "application/json", body: JSON.stringify({ code: status === 200 ? 0 : status, message: status === 200 ? "ok" : "unauthorized", data }) });
  });
  await page.route("**/healthz", route => route.fulfill({ status: 200, body: "ok" }));
  return { unexpected, methods };
}
async function signIn(page: Page, role: "Student" | "Department administrator" | "System administrator") {
  await page.goto("/");
  await page.getByRole("button", { name: role, exact: false }).click();
  await expect(page.getByLabel("Username")).not.toHaveValue("");
  await expect(page.getByLabel("Password")).not.toHaveValue("");
  await page.getByRole("button", { name: "Sign in", exact: true }).click();
}

test("student can ask and open an official citation", async ({ page }) => {
  const api = await fixture(page, user("student"));
  await signIn(page, "Student");
  const input = page.getByPlaceholder("Ask about a campus policy, process or deadline…");
  await input.fill("How can I order my transcript?"); await input.press("Enter");
  await expect(page.getByText("Order your official academic transcript.", { exact: false })).toBeVisible();
  await page.getByText("View 1 policy source", { exact: false }).click();
  await expect(page.getByRole("link", { name: "Academic Transcripts" })).toHaveAttribute("href", /^https:\/\/www.monash.edu\//);
  expect(api.methods).toContain("POST /api/v1/chat"); expect(api.unexpected).toEqual([]);
});

test("department administrator has policy tools without cross-campus review", async ({ page }) => {
  const api = await fixture(page, user("department_admin"));
  await signIn(page, "Department administrator");
  await page.getByRole("button", { name: /Knowledge library/ }).click();
  await expect(page.getByRole("heading", { name: "Upload a policy" })).toBeVisible();
  await expect(page.getByRole("button", { name: /Review queue/ })).toHaveCount(0);
  await expect(page.getByRole("button", { name: /Quality improvement/ })).toHaveCount(0);
  await page.getByLabel("Search policies").fill("Transcripts");
  await expect(page.getByText("Campus Emergency", { exact: true })).toHaveCount(0);
  await page.getByRole("button", { name: "View versions", exact: true }).click();
  expect(api.methods).toContain("GET /api/v1/documents/policy-1/versions"); expect(api.unexpected).toEqual([]);
});

test("system administrator can filter the policy library and sign out", async ({ page }) => {
  const api = await fixture(page, user("system_admin"));
  await signIn(page, "System administrator");
  await page.getByRole("button", { name: /Knowledge library/ }).click();
  await expect(page.getByRole("heading", { name: "Create a department" })).toBeVisible();
  await page.getByLabel(/^Department/).selectOption(otherDepartment._id);
  await expect(page.getByText("Campus Emergency", { exact: true })).toBeVisible();
  await expect(page.getByText("Academic Transcripts", { exact: true })).toHaveCount(0);
  await page.getByRole("button", { name: "Sign out" }).click();
  await expect(page.getByLabel("Username")).toBeVisible();
  expect(api.unexpected).toEqual([]);
});

test("quality workbench saves attribution and blocks approval after failed regression", async ({ page }) => {
  const api = await fixture(page, user("system_admin"));
  await signIn(page, "System administrator");
  await page.getByRole("button", { name: /Quality improvement/ }).click();
  await page.getByRole("button", { name: "Missing transcript instructions" }).click();
  await expect(page.getByRole("region", { name: "Feedback detail" })).toContainText("Previous answer.");
  await page.getByLabel("Issue category").selectOption("retrieval");
  await page.getByRole("button", { name: "Save classification" }).click();
  await expect(page.getByText("Classification saved.")).toBeVisible();
  await page.getByRole("button", { name: "Excerpt strategy", exact: true }).click();
  await expect(page.getByText(/regression_failed/)).toBeVisible();
  await page.getByLabel("Decision reason").fill("Needs another validated regression");
  await expect(page.getByRole("button", { name: "Approve for release review" })).toBeDisabled();
  expect(api.methods).toContain("POST /api/v1/admin/learning/actions");
  expect(api.unexpected).toEqual([]);
});

test("narrow student sidebar leaves citations reachable", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  const api = await fixture(page, user("student"));
  await signIn(page, "Student");
  const menu = page.getByRole("button", { name: "Conversations", exact: true });
  await expect(menu).toHaveAttribute("aria-expanded", "false");
  await menu.click();
  await expect(menu).toHaveAttribute("aria-expanded", "true");
  const search = page.getByLabel("Search conversations");
  await search.fill("missing");
  await search.press("Escape");
  await expect(search).toHaveValue("");
  await expect(menu).toHaveAttribute("aria-expanded", "true");
  await page.keyboard.press("Escape");
  await expect(menu).toHaveAttribute("aria-expanded", "false");
  await expect(menu).toBeFocused();
  await menu.click();
  await page.getByRole("button", { name: "New conversation" }).click();
  await expect(menu).toHaveAttribute("aria-expanded", "false");

  const input = page.getByPlaceholder("Ask about a campus policy, process or deadline…");
  await input.fill("How can I order my transcript?");
  await input.press("Enter");
  await page.getByText("View 1 policy source", { exact: false }).click();
  await expect(page.getByRole("link", { name: "Academic Transcripts" })).toBeInViewport();
  expect(api.unexpected).toEqual([]);
});

test("student starting a new conversation cannot receive a late citation from the previous one", async ({ page }) => {
  await fixture(page, user("student"));
  // Simulate a transport that still delivers the response after cancellation.
  await page.addInitScript(() => {
    const fetchRequest = window.fetch.bind(window);
    window.fetch = (input, init) => String(input).endsWith("/api/v1/chat")
      ? fetchRequest(input, { ...init, signal: undefined }) : fetchRequest(input, init);
  });
  await signIn(page, "Student");
  let release!: () => void;
  const gate = new Promise<void>(resolve => { release = resolve; });
  await page.route("**/api/v1/chat", async route => {
    await gate;
    await route.fallback();
  });
  const input = page.getByPlaceholder("Ask about a campus policy, process or deadline…");
  await input.fill("How can I order my transcript?");
  const pending = page.waitForRequest("**/api/v1/chat");
  await input.press("Enter");
  await pending;
  await page.getByRole("button", { name: "New conversation" }).click();
  const response = page.waitForResponse("**/api/v1/chat");
  release();
  await (await response).finished();
  await input.fill("New question");
  await expect(page.getByRole("button", { name: "Send question" })).toBeEnabled();
  await expect(page.getByRole("heading", { name: "How can we help you today?" })).toBeVisible();
  await expect(page.getByText("View 1 policy source", { exact: false })).toHaveCount(0);
  await expect(page.getByText("Order your official academic transcript.", { exact: false })).toHaveCount(0);
  // A stale assistant-only message can stay hidden until a user message arrives.
  const second = page.waitForRequest("**/api/v1/chat");
  await input.press("Enter");
  expect((await second).postDataJSON().session_id).not.toBe("contract-session");
  await expect(page.getByText("View 1 policy source", { exact: false })).toHaveCount(1);
});

test("repeated references follow the selected claim and never invent a link or source", async ({ page }) => {
  await fixture(page, user("student"));
  await signIn(page, "Student");
  await page.route("**/api/v1/chat", route => route.fulfill({ json: { code: 0, data: {
    session_id: "two-claims", answer: "First statement. [E1]\nSecond statement. [E1] [E4]",
    citations: [{ doc_id: "one", doc_title: "Sample", dept_id: "student-services", chunk_index: 0,
      section_path: null, snippet: "First statement.", source_url: "https://www.monash.edu.example.org/" }],
    retrieved_count: 1, confidence: 0.5, verification: { passed: false, score: 0, issues: [] },
  } } }));
  const input = page.getByLabel("Ask MonashMate");
  await input.fill("Show both claims");
  await input.press("Enter");
  const refs = page.getByRole("button", { name: "Read source 1" });
  await expect(refs).toHaveCount(2);
  await expect(page.getByRole("button", { name: "Read source 4" })).toHaveCount(0);
  await refs.first().click();
  const reader = page.getByRole("dialog", { name: "Policy sources" });
  await expect(reader.getByText("Section #0")).toBeVisible();
  await expect(reader.getByRole("link")).toHaveCount(0);
  await expect(reader.locator("mark")).toHaveText("First statement.");
  await refs.last().click();
  await expect(reader.locator("mark")).toHaveCount(0);
  await expect(reader.getByText("Second statement.")).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(reader).toHaveCount(0);
});

test("stop cancels the pending fetch and preserves the draft", async ({ page }) => {
  await fixture(page, user("student"));
  await signIn(page, "Student");
  let release!: () => void;
  const gate = new Promise<void>(resolve => { release = resolve; });
  await page.route("**/api/v1/chat", async route => { await gate; await route.fallback(); });
  const input = page.getByLabel("Ask MonashMate");
  await input.fill("An unanswered question");
  const requested = page.waitForRequest("**/api/v1/chat");
  const aborted = page.waitForEvent("requestfailed", req => req.url().endsWith("/api/v1/chat"));
  await input.press("Enter");
  await requested;
  try {
    await input.fill("Keep this draft");
    await page.getByRole("button", { name: "Stop waiting" }).click();
    await aborted;
    await expect(input).toHaveValue("Keep this draft");
    await expect(page.getByRole("main").getByRole("alert")).toHaveCount(0);
    await expect(page.getByRole("button", { name: "Send question" })).toBeEnabled();
  } finally { release(); }
});
