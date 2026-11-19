# Local refund preview

All three records are synthetic Monash Australia scenarios. AUD amounts are stored as integer cents. The scenarios reference Monash's public refund guidance reviewed on 2026-11-19:
https://www.monash.edu/students/admin/fees/refunds-remission-credit/apply-refund

The amounts, statuses and DEMO references are fictional. They do not establish actual eligibility, settlement or a refund timeline.

Explicitly enable this fixture with WATCHOPS_CAMPUS_REFUND_DEMO_FILE pointing at refunds.json when starting a local preview. The default runtime reads the finance projection in MySQL. The fixture reader replaces that projection only when explicitly configured. Generated answers always display DEMO DATA and a fictional-data notice and link to the official page.

The local monashmate_preview_test database contains student accounts student, refund_pending and refund_paid. They share the existing student preview password. Ask “Where is my refund?” to view processing AUD 1250.00, pending AUD 800.00 and paid AUD 2400.00 respectively.

Verified through the actual login and chat API for all three accounts and HTTP 200 for the frontend. Focused Go tests, vet and department/graph race checks passed. No real model API calls were made. This preview uses unavailable loopback model endpoints so other model-dependent questions require separately configured providers.
