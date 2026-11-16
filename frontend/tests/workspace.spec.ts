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
