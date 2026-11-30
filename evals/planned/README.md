# Evaluation plans and pilot records

Plan documents describe proposed studies; result records below state their
run status and validity explicitly. Each scored study must freeze its task set,
model/runtime, budget, environment, and evaluator before the run begins.

## Skills and repository memory

[`skills-memory/README.md`](skills-memory/README.md) tracks exploratory evidence
and a possible controlled issue-level comparison. There is no matched memory
on/off result that establishes a coding benefit. The standalone labeled
retrieval scorer and its synthetic dataset are not part of the evaluation
plan. Configs under that folder are starting settings; they do not represent
completed arms.

## Recursive self-improvement

[`rsi-self-improvement.zh-CN.md`](rsi-self-improvement.zh-CN.md) records the
current RSI proposal, evidence from the unresolved SWE-bench Mini tasks, recent
research references, and a gated plan for candidate generation and validation.
It is a plan, not a completed benchmark result. Existing archived traces can be
used now; only changes to the in-progress trace schema/collector are deferred.
The Go runner's example configuration is in
[`rsi-run-config.example.json`](rsi-run-config.example.json).
The November 23 #8035 pilot officially resolved its task, with manual recovery
of a candidate-gate false negative; it is not evidence of a general RSI lift.
See [`rsi-pilot-20261123-results.zh-CN.md`](rsi-pilot-20261123-results.zh-CN.md).
The November 24 #9461 attempt is recorded in
[`rsi-pilot-20261124-results.zh-CN.md`](rsi-pilot-20261124-results.zh-CN.md);
its candidate passed repository checks, but the solve was stopped before any
task edit or official evaluation, so it has no benchmark score.
