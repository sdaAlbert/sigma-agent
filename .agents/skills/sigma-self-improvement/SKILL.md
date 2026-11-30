---
name: sigma-self-improvement
description: "Improve Sigma's Go agent runtime, prompts, tools, workflows, skills, or extension ecosystem using trace evidence and isolated candidate evaluation."
---

# Sigma Self Improvement

Use the workflow that matches the requested change. User instructions define the active scope. Historical trace analysis is supported even when the current trace schema is still evolving; use an adapter and preserve the raw records.

## RSI candidate cycle

1. Read the supplied answer-free trace evidence and identify one recurring, measurable behavior gap. State the signal and a testable hypothesis before editing.
2. Trace the behavior to its Go implementation, prompt, tool, workflow, or context policy. Prioritize a general harness change over a task-specific workaround or documentation-only change.
3. Make one bounded production change and add a focused regression test. If an exact-match edit fails, read a narrower range and use a smaller patch; do not repeat the same failed edit.
4. Build and run the focused checks. Review the final diff and confirm that the change does not include benchmark answers, task patches, hidden tests, or evaluator feedback.
5. Stop after one candidate cycle. Keep the parent untouched; let the RSI runner validate and evaluate the isolated candidate. Do not install, publish, or promote it automatically.

Trace evidence may include tool names, coarse success/failure labels, timings, output-size counts, event order, and source hashes. It must not include issue text, tool arguments, code-edit bodies, raw outputs, hidden tests, or answer material. Do not execute calls from recorded traces.

## Tool or workflow extension cycle

1. Choose one capability gap and define minimum input/output, side effects, and failure/retry behavior.
2. Create a candidate package in an isolated directory. Add a precise schema and truthful permissions; prefer command tools for wrapping existing local programs, JS handlers for custom logic/lifecycle hooks, and MCP adapters for external services.
3. Run `sigma-agent --validate-extension-package <candidate-dir>`. This checks declarations, schemas, and JS syntax; it does not prove runtime behavior.
4. Exercise the candidate in a disposable/trusted scenario, including invalid inputs, permission behavior, partial failure, output limits, and workspace effects.
5. Record the candidate revision, scenario, baseline, outcome, costs, and regression risks. Do not install, hot-reload, publish, or promote it automatically.

## Evaluation and safety

- Separate candidate compile/test failures, infrastructure failures, interrupted runs, and completed-but-unresolved task results.
- Report turns, tool calls, token use, runtime, and verification effort alongside task quality.
- Keep benchmark task repositories and evaluator artifacts separate from the RSI Agent context. The solver receives only the issue and clean task checkout; the evaluator alone receives private grading inputs.
- For Docker benchmarks, preserve task images, containers, worktrees, and caches until evaluation and archive are complete. Follow `AGENTS.md` and `evals/swebench-verified-mini/benchmark-protocol.md`.
- Never overwrite the parent or an earlier run. Preserve every candidate, manifest, failure log, and score for later comparison.
