# Benchmark issue index

The recurring study-level issue index has been consolidated into
[Operational issue patterns and recoveries](experiment-method.md#operational-issue-patterns-and-recoveries)
in the experiment method, so the benchmark process and its common recovery
rules are in one place. This file remains as a link for older references.

Task-specific symptoms and outcomes are in the [consolidated task reports](tasks/README.md).
Detailed traces and per-run recovery records remain in each run's archive.

## 2026-11-20 — django__django-11815 (manual-20261120-django-11815)

- Stage: one-task DeepSeek rerun and official evaluation; full recovery log: [run archive](../../../archive/benchmarks/swebench-verified-mini/runs/manual-20261120-django-11815/evaluation-issues.md).
- Symptom/outcome: candidate patch applied, official evaluator completed without infrastructure errors, but unresolved (F2P 0/2; failures: `test_serialize_class_based_validators`, `test_serialize_enums`; P2P 44/44). Exact-base gold control resolved (F2P 2/2, P2P 44/44). Agent-local verification passed, but it did not predict the official target-test result.
- Recovery/validity: no retry was run. Classified complete and valid, official result unresolved; task inputs, model trace, patch, evaluator reports, and environment metadata are in the linked archive.

### 2026-11-20 follow-up — django__django-11815 guidance retest

- Agent attempt `a01de585-21e4-4fc0-842e-d7173eb346fc` is **invalid/incomplete**: the prebuilt command image was absent, the Agent switched to `python:3.9` and local dependency stubs, and execution stopped before completion. Keep separate from valid benchmark counts.
- The extracted candidate was independently evaluated with the exact-base official evaluator after resetting the test file and applying the official test patch: **resolved, F2P 2/2, P2P 44/44, errors 0**. This indicates the updated acceptance guidance produced the expected bracket-form fix, but does not convert the Agent attempt into a valid benchmark run.
- Comparison and root cause: [follow-up diagnosis](../../../archive/benchmarks/swebench-verified-mini/runs/manual-20261120-django-11815-guidance-retest/diagnosis.md). Environment, partial Agent trace, candidate, and evaluator artifacts: [follow-up archive](../../../archive/benchmarks/swebench-verified-mini/runs/manual-20261120-django-11815-guidance-retest/).

### 2026-11-20 valid guidance retest — django__django-11815

- Agent run `15c15e14-5d50-46ba-b653-eda663fbac59` completed in the preflighted offline command image; local verification passed after the Agent updated expected tests to `.A` / `.DOTALL`.
- Official result: **unresolved**, F2P 0/2 (`test_serialize_class_based_validators`, `test_serialize_enums`), P2P 44/44, evaluator errors 0. This is the valid current-Runtime result; do not count the separately scored patch from the invalid/incomplete guidance retest as an Agent-run success.
- Full trace, patch, evaluator report, skill snapshot, and manifest: [valid guidance retest archive](../../../archive/benchmarks/swebench-verified-mini/runs/manual-20261120-django-11815-valid-r3/).

### 2026-11-20 MiniMax required-contract attempt — django__django-11815

- Agent run completed in 64 turns / 82 tool calls and officially produced a resolved candidate (F2P 2/2, P2P 44/44). Full artifacts: [MiniMax contract run](../../../archive/benchmarks/swebench-verified-mini/runs/manual-20261120-django-11815-minimax-contract/evaluation-issues.md).
- **Validity:** do not count as a clean offline Agent success. The CLI's separate GitHub MCP flag defaulted to enabled and the Agent called mcp__github__list_commits, receiving upstream fix information. The patch score is valid; the run is invalid for attributing success to the model or forced contract. A comparable run must explicitly use -github-mcp=false.
- The contract gate did block source writes until recording Status['GOOD'] as the exact acceptance form. No commit was created.

### 2026-11-20 DeepSeek forced-contract recovery — django__django-11815

- First DeepSeek attempt stopped at turn 7 before any source change because malformed model tool JSON crashed session snapshot encoding. It is archived as **invalid/incomplete**: [failure record](../../../archive/benchmarks/swebench-verified-mini/runs/manual-20261120-django-11815-deepseek-contract-incomplete/evaluation-issues.md).
- Fixed Runtime at the response boundary: malformed tool JSON is normalized only for safe persistence, the tool is not executed, and an actionable tool error lets the model continue. The exact failure is covered by TestSessionRejectsMalformedToolJSONAndContinues; the test failed before the fix and passed after.
- A clean retry used DeepSeek Flash, forced the contract gate, and explicitly set --github-mcp=false. It completed in 18 turns / 22 tool calls. Official evaluation resolved the task: **F2P 2/2, P2P 44/44, errors 0**. Full trace and report: [retry archive](../../../archive/benchmarks/swebench-verified-mini/runs/manual-20261120-django-11815-deepseek-contract-retry/evaluation-issues.md).
- This is a valid run, but a single run does not establish that the contract gate caused the success. No commit was created.

## 2026-11-23 — RSI #8035 gold-control preparation (batch-rsi-20261123-sphinx8035)

- Stage/outcome: infrastructure preparation and gold control stopped before environment-image completion; RSI candidate generation and official scoring did not start. Classified **invalid/incomplete**.
- Symptoms: first base-image build hit Ubuntu apt 502s; Aliyun HTTPS lacked CA certificates. Host Docker build using Aliyun HTTP recovered the generic base image. Official harness then spent about three minutes resolving Conda metadata and completed tox/Jinja2 package installation, but no completed Sphinx test environment image or official report appeared before the user stopped the process.
- Recovery/status: harness stopped; no benchmark containers remained. Retained task checkout, prepared images, Docker build cache, and logs for a clean resume. Full record: [RSI #8035 interrupted gold-control attempt](../../../archive/benchmarks/swebench-verified-mini/runs/batch-rsi-20261123-sphinx8035/evaluation-issues.md).

- Follow-up: run `bdafb02b2f2d4614` was stopped at RSI meta turn 14 after the research policy was corrected to allow task-agnostic web search; no candidate validation, solver, or evaluator was started. A new split meta/solver configuration is being used. The accidental temporary evaluator/base images and their identified build caches were removed; the original command/evaluator images remain.

## 2026-11-23 — RSI web research and #8035 resolved pilot

- RSI research used task-agnostic web search with MiniMax M3; it was barred from searching task identifiers, issue/repository material, traces, gold patches, or hidden tests. The DeepSeek task solver remained offline with GitHub MCP disabled.
- The raw RSI manifest was marked candidate-generation-failed because the compiled runner missed a newly created, untracked Go regression test. The candidate was preserved and manually validated. An RSI-authored Sphinx test fixture also referenced a nonexistent member and used incorrect expected indentation; after correcting the test to match the fixture/helper, the focused test passed (3 passed, 62 deselected). No candidate production code changed for this correction.
- The official #8035 evaluation reused the original images, applied the code-only candidate patch, and resolved the task: F2P 1/1, P2P 2/2, no failures. **Valid completed pilot; one task is not evidence of general RSI lift.** Detailed record and artifacts: [batch record](../../../archive/benchmarks/swebench-verified-mini/runs/batch-rsi-20261123-sphinx8035/evaluation-issues.md), [attempt adjudication](../../../archive/benchmarks/swebench-verified-mini/runs/batch-rsi-20261123-sphinx8035/attempt-20261123-meta-web/final-adjudication.json).
- Post-archive cleanup removed the stopped task evaluator container after report verification; original command/evaluator images and the unrelated Qdrant service remain.

## 2026-11-24 — RSI two-task retest (batch-rsi-20261124-two-task)

- `sphinx-doc__sphinx-11510`: **incomplete/unscored** after 128 turns; no focused test passed, so official evaluation was not run. Only `sphinx/parsers.py` changed. [Task archive](../../../archive/benchmarks/swebench-verified-mini/runs/batch-rsi-20261124-two-task/sphinx-doc__sphinx-11510/final-adjudication.json).
- `sphinx-doc__sphinx-9461`: **candidate validation failed/unscored**. The isolated official target-test preflight found 3 failures and 59 passes (`test_pyproperty`, `test_properties`, `test_class_properties`); official evaluator was not run, and no hidden feedback was returned to the Agent. [Task archive](../../../archive/benchmarks/swebench-verified-mini/runs/batch-rsi-20261124-two-task/sphinx-doc__sphinx-9461/final-adjudication.json).
- Recovery/validity: both runs used the frozen RSI candidate and offline solver. Historical evaluator image digests and archived Docker recipes were reused; only missing evaluator tags were pulled and command images rebuilt locally. Full setup, validity, and RSI interpretation: [batch record](../../../archive/benchmarks/swebench-verified-mini/runs/batch-rsi-20261124-two-task/evaluation-issues.md). Preserve task environments and images; neither task contributes an official score.

- 2026-11-24, batch-rsi-20261124-two-task, task sphinx-doc__sphinx-9461, stage offline task run: Sigma was user-stopped during source analysis at turn 64 (70 tool calls), before any tracked task edit; no official evaluator run or score. Recovery: process stopped and the task worktree, both Docker images, RSI candidate and full trajectory were preserved. Validity: invalid/incomplete (user-requested stop). [Detailed run record](../../../archive/benchmarks/swebench-verified-mini/runs/batch-rsi-20261124-two-task/sphinx-doc__sphinx-9461/rsi-continuation-02/run-record.json).
- 2026-11-24 cleanup follow-up for sphinx-doc__sphinx-9461: the user abandoned the experiment after it was archived. Removed its command and evaluator image digests and both dedicated worktrees; no task container existed. Preserved the archived trajectory/records, shared task cache and Qdrant. [Cleanup record](../../../archive/benchmarks/swebench-verified-mini/runs/batch-rsi-20261124-two-task/sphinx-doc__sphinx-9461/rsi-continuation-02/run-record.json).
