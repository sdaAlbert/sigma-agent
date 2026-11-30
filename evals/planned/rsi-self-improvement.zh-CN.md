# Sigma RSI 计划与未解任务评估报告

日期：2026-11-20
状态：计划与证据盘点；尚未启动新一轮 benchmark 运行

## 结论先行

**RSI（Recursive Self-Improvement，递归自我改进）可能提高 Sigma 解决部分未解 SWE-bench 任务的概率，但现有证据不足以承诺它能解决剩余十题。** 论文证明的是在特定 Agent、任务子集和评测条件下，迭代修改 Agent harness/tooling 可以提高分数；不是让 Sigma 自改一次就能解剩下所有题。

本地的“十题”要拆成：**9 题有官方 unresolved 评分，加上 #9229 一题没有官方候选评分、按进度口径算未解决**。#8548 的记录明确写了用户要求不再重跑，所以本计划不会把它列为可自动重测项。运行中断、未完成和官方 unresolved 分开统计，不能把它们混成同一类模型失败。

建议直接从已有旧 trace 开始：Go runner 离线解析归档 transcript/events 与公开任务结果，再将跨任务脱敏汇总交给 RSI 候选 Agent 自动归纳通用失败模式、提出并实现改进；候选可涉及工具、prompt、planning、反思、自我修正、上下文/记忆、续跑、评测等 Sigma harness 部件。**新 trace 格式不是开工前提**，只关系到后续采集是否更完整。冻结 RSI 候选后，再由独立解题进程做任务求解。唯一的答案边界是：候选 Agent 与解题 Agent 均不能获得 gold patch、参考 PR/commit、隐藏测试内容或等价答案材料；候选 Agent 也不获得逐题 trace、ID、任务文本或单题评分。

## 本地基线与十题状态

来源：[SWE-bench Verified Mini 结果总览](../swebench-verified-mini/evaluation-results.zh-CN.md)、[失败分析](../swebench-verified-mini/failure-analysis.md)。

可直接使用的归档 trace 规模见[已有轨迹分析报告](../../../archive/benchmarks/swebench-verified-mini/agent-trace-evaluation-report-2026-11-16.md)：找到 50 份可解析 transcript JSON，覆盖 28 个任务 ID、3,901 次工具调用；另有 126 份事件/trace JSONL，覆盖 83 个 session 和 43 个任务 ID。它不是 50 个独立任务，也不是完整覆盖 50 题；不同历史格式和续跑片段需要先归一化、按 run/session/task 去重和链接结果。这个已有数据量足以启动第一轮 retrospective RSI，不必等新格式。

| 任务 | 当前证据 | 主要失败模式 | RSI 重试判断 |
|---|---|---|---|
| `sphinx-doc__sphinx-10435` | 官方 unresolved，F2P 0/1，P2P 74/74 | TeX 注释 `%` 与换行边界理解错误；自测预期与官方目标相反 | 可以定向重试；先把逐字符验收契约写清，不能只加提示文字 |
| `sphinx-doc__sphinx-11510` | 官方 unresolved，F2P 0/2，P2P 0/7 | Include 修复扩散到其他 directive，目标失败且引入回归 | **优先开发题**：测试修改范围约束、回归门禁和数据流定位 |
| `sphinx-doc__sphinx-7590` | 官方 unresolved，F2P 0/1，P2P 24/24；运行也曾中断 | UDL lexer 消费下划线两次、suffix 覆盖不完整；另有请求序列中断 | 不宜只加轮数；先验证恢复，再用 lexer 边界用例验候选 |
| `sphinx-doc__sphinx-7748` | 官方 unresolved，F2P 0/2，P2P 12/12 | overload 提取链路未查清，预算结束前未完成验证 | 可以试；围绕提取→签名→autodoc 输出设检查点 |
| `sphinx-doc__sphinx-7985` | 官方 unresolved，F2P 0/2，P2P 3/3；重测未形成源码改动 | 从分析到生产改动没有收敛 | RSI 阶段门控可能有帮助；预算应低于历史累计成本 |
| `sphinx-doc__sphinx-8035` | 官方 unresolved，F2P 0/1，P2P 1/2；160 与 200 轮候选字节一致 | 重复沿用同一实现，后续轮次无进展且有回归 | **优先开发题**：测试无增量时停止或换假设，不要再加轮数 |
| `sphinx-doc__sphinx-8548` | 官方 unresolved，F2P 1/1、P2P 4/5；后续续跑未完成 | 修复继承注释时扩大了默认成员集合 | 纳入 RSI 候选确认；检查父类注释查找与默认成员筛选是否分离 |
| `sphinx-doc__sphinx-8638` | 官方 unresolved，F2P 0/1、P2P 33/34；续跑未完成 | 同名对象链接语义/代码层定位问题；中断前未收尾 | 可作为确认任务，先核实预算与最终验收流程 |
| `sphinx-doc__sphinx-9461` | 官方 unresolved，F2P 0/3、P2P 59/59；累计 176 轮后中断 | classmethod/property 组合语义未实现完整 | 可定向重试；需给局部复现和预算上限，无进展则停 |
| `sphinx-doc__sphinx-9229` | 无候选官方评分；按进度口径未解决 | 约 3.4M 输入 token、128 轮后仍无 tracked production patch，只有 scratch 探索 | 适合作为“分析转实现”压力测试；新旧无分数可比较 |

历史配置涉及不同模型、Skills、Memory、预算和 runtime；表中状态是重测线索，不是公平的 RSI 前后对照，也不能说明单一因素导致了失败。

## RSI 第一版：旧轨迹驱动的候选演化循环

Sigma 第一版 RSI 不做无边界的“自己修改自己并立即上线”。先实现离线候选循环：

```text
归一化旧 trace / transcript / 评测结果
        ↓
RSI 自动发现反复出现的失败模式并提出改进假设
        ↓
从冻结 parent 生成一个或多个候选（代码、prompt、tools、workflow 等）
        ↓
静态检查 / 编译检查 / 确定性场景检查 / trace 回放
        ↓
候选在独立任务环境中运行，官方 evaluator 评分
        ↓
保留候选谱系与评分 → 在未泄漏答案的确认任务上验证
        ↓
归档 parent、候选、任务环境、评测结果和成本
```

RSI 的探索阶段不限定只能改一类因素，也不限定具体搜索/演化方法。它可以分析轨迹、提出多个假设、修改 Go harness、prompt、工具、workflow、Skill、上下文/记忆和续跑策略，并组合候选。为了后续知道“哪种改动起作用”，评测阶段要给候选留分支、记录 diff；如果多个因素一起改变，就把收益归因给组合版本，不能臆测单项因果效果。需要单项归因时再为候选做消融或单变量对照。

唯一硬边界是答案隔离：实验编排器可在离线端关联旧执行轨迹、候选 patch 与最终评分，用于产生跨任务统计；候选 Agent 只收到已脱敏的总体统计，不读任何逐题记录。任何阶段均不得读取 gold/reference patch、目标 PR/commit、隐藏测试正文或能直接还原答案的官方诊断。测试某任务时，不把该题旧 transcript、候选 patch 或 task-specific memory/hint 放进解题 Agent 上下文。允许 RSI 根据多条轨迹抽取与单题答案无关的通用机制（例如“最后一次编辑后必须重跑目标测试”）。

每个候选从冻结 parent 派生并记录来源假设、diff、构建哈希、配置哈希、静态校验、场景结果和成本。可以自动生成、构建和评估候选，不要求人手工阅读每一条旧 trace；但无论自动化程度如何，候选都不能覆盖 parent 或把本任务答案注入解题上下文。静态校验只检查结构、Schema 和 JS 语法，不等于行为正确或安全；实际行为只在隔离任务环境运行。运行中的注册表不热替换。

## 分阶段执行

### 阶段 0：读取并整理已有 trace

1. 直接读取归档的 transcript 与 trace/event JSONL，兼容不同文件名/字段和 continuation；2026-11-24 pilot 实际聚合了 35 个关联任务、52 份 transcript 和 132 份 event 文件。内部分析副本保留原始路径/hash。
2. 按 task、run、session、continuation 在离线分析端关联运行与公开评分。RSI 候选生成端只收到跨任务聚合统计，不收到 task ID、文件路径/hash、单题 trace、issue、patch 或单题评测标签。缺字段标为 unknown，不猜测。
3. 旧 40/50 是异质历史结果，供 RSI 发现问题和选择候选，不作为受控 A/B 的基线；单独留出确认任务和新的任务集。
4. 新 trace schema 暂不修改。后续若改采集器，只需另写适配器映射到 canonical record，并验证新旧解析一致，不阻塞旧数据先跑。

### 阶段 1：RSI 从跨任务行为统计提出并实现候选

给 RSI 优化器 Sigma 源码、跨任务脱敏行为统计、通用代码仓库和可用验证工具。让它根据聚合的停滞、工具错误、修改/验证流程、恢复统计提出通用候选，并进行静态检查、构建、trace replay 或确定性场景验证。优化器不读取逐题轨迹。可以并行生成不同候选/组合，并维护 parent-child archive；RSI 可以自己选择具体方法。公开资料研究可用当前模型供应商的官方 Search API 和通用 Agent 工具；搜索词与来源写入审计记录，不能包含目标 task ID、仓库/issue 内容或答案线索。为防止 host shell 绕过候选目录，Meta 的命令执行固定在预先准备的 Docker image 与 workspace filesystem scope；Meta 使用 Sigma 内置工具、DeepSeek 官方 Search API、专用 GitHub MCP 和 Skills，但禁用任意配置的 MCP server、workflow extensions 与用户自定义 host command tools，且不挂载 task checkout、原始逐题 trace 或 evaluator 文件。

在目标任务重测时，候选解题 Agent 只获得普通 issue 和干净任务环境，不获得该题旧 trace、旧候选 patch、参考答案、gold PR/commit 或隐藏测试材料。官方 evaluator 完成后，RSI 的候选选择器可使用预先规定的结果标签/分数比较版本；详细失败输出应与解题 Agent 隔离。

### 阶段 2：单题跑通 RSI 闭环

2026-11-23 的首个闭环试点使用 **`sphinx-doc__sphinx-8035`**，官方 F2P 1/1、P2P 2/2；这只证明该次流程跑通，不能称为 RSI 带来的泛化提升。2026-11-24 对此前未解决的 **`sphinx-doc__sphinx-9461`** 做了一个确认尝试，但在第 64 回合、70 次工具调用仍处于代码分析时按用户要求停止；没有任务源码改动，也没有官方评分，记录为 `invalid/incomplete`。该尝试不计为解题成功或官方 unresolved。

逐题运行条件、恢复细节与完整归档分别见 [#8035 已评分 pilot](rsi-pilot-20261123-results.zh-CN.md) 和 [#9461 中止尝试](rsi-pilot-20261124-results.zh-CN.md)。

一次完整 pilot 顺序：

1. Go runner 解析已有 transcript 和事件/trace JSONL，写 manifest 与脱敏的跨任务聚合 evidence；完整路径/hash 留在实验记录中，不传入候选。
2. Sigma RSI 优化器基于跨任务汇总、Sigma 源码和仓库内的一手方法资料修改隔离 candidate；候选阶段不知道 #8035，也看不到其任务专属旧 trace/patch/评分。
3. 编译 candidate，并执行配置中的 `go test ./...` 等验证命令。验证失败则不启动题目 Agent。
4. 冻结 candidate hash 后，用新进程在干净 base checkout 上只提供原始 issue。runner 将求解配置强制改为 Docker/workspace scope、关闭容器网络、web search、GitHub MCP、workflow extensions、Memory 和用户自定义 host command tools；允许加载任务 checkout 内预先审阅的通用 Skills。**调用方**必须在归档记录中记录这些 Skills 的路径与 hash；RSI runner 不替调用方检查或 allowlist Skill 内容。runner 必须先确认 command image 已在本机，缺失时在启动模型前停止，不能靠 Agent 阶段拉取镜像恢复。
5. 保存 raw patch，再由 runner 生成 source-only prediction；用 SWE-bench 官方 evaluator 评分。evaluator 结果只返回分数给 runner，不回灌隐藏测试详情给解题 Agent。
6. runner 比较历史分数与本次结果、自动标记候选是否改善并归档全部阶段产物。没有新 source patch、验证失败、Agent 中断或 evaluator 错误都保留为对应状态，不伪装成 task unresolved。

这一个题足以验证 ingestion → RSI 生成 → candidate build/test → issue solve → 官方评分 → 选择/归档是否跑通；它不足以估计 RSI 的一般收益。此 pilot 完成后若要报告因果提升，再用更多冻结任务做 baseline/candidate 对照。

若要回答“Spec/验收契约是否有效”，仍使用[简历量化证据计划](../resume-metrics-plan.zh-CN.md)的实验 1 做 Issue-only 与 Spec 工作流对照；本次 RSI pilot 不是那项 A/B 实验。

## 指标与解释规则

**解题结果**：官方 resolved 题数/有效完成且评分的任务数、F2P 全通过率、P2P 无回归率、可评分补丁率。逐题报告；环境错误、provider 中断和未完成不能混入官方 unresolved 分母。

**RSI 过程**：候选静态/编译/行为检查通过率；首次分析到 tracked diff 的轮数；最后一次源码编辑后目标测试和 diff review 完成率；无进展轮数与停滞时正确停止比例；每题 turns、tool calls、input/output/cache tokens、Agent wall time、Docker/evaluator 时间。

**解释规则**：

- 历史十题上多解决几题，只能表述为“在这批定向重测上解决 X/Y”，不能外推为普遍成功率。
- P2P 回归即使 F2P 通过也不能算 resolved。
- 只减少 token/轮数而未提高质量，要报告为效率改善。
- 只在开发任务上改善、确认任务不改善，则先归类为针对性优化，不推广。
- 归档 parent、候选、原始轨迹、任务容器/镜像、evaluator 记录，不覆盖失败证据。

## RSI 能不能解剩余十题？

**可以用 RSI 提高成功机会，但现在不该承诺十题全部解出。** 比较可能被 harness 改善的是 #8035/#9229 这类长期无进展仍继续消耗预算，以及 #11510/#8548 这类补丁范围和回归约束问题。检查点、差分审查、目标测试门槛和按进展续跑直接对应这些机制短板。

TeX、lexer、autodoc 等语义问题最终仍依赖基础模型推理出正确实现。RSI 可以改善任务规划、测试生成、代码路径定位，却不能保证补足领域知识；新增工具和自动生成 Skill 也可能带来新回归。对 #7590、#7748、#8638、#9461 的成功率不能从 RSI 论文直接推导。

建议的首要目标是：**RSI 是否能让 Sigma 更快到达可验证的生产补丁，并在不增加 P2P 回归的情况下提高官方 resolved 数。** 先导若无源码/目标测试进展就停；开发任务显示机制收益后，再进入冻结候选确认轮。是否继续跑其余允许重测题由门槛结果决定。

## 近期研究和参考项目

下面均是论文/作者在特定系统和设置下的报告值，不可直接预测 Sigma 的提升：

1. [SICA: A Self-Improving Coding Agent](https://arxiv.org/abs/2504.15228) 在一组 SWE-bench Verified 子集上报告 17% 到 53%。启发是把可修改的 Agent harness 纳入改进对象；这不是 Sigma 的结果，也不是对 Sigma 未解十题的外推。
2. [Darwin Gödel Machine](https://arxiv.org/abs/2505.22954) 通过修改 Agent、运行 benchmark、维护候选 archive，在作者设置中报告 SWE-bench 20% 到 50%。启发是保留多个候选与 parent，并用验证信号选择；代价是评测成本和对固定 benchmark 过拟合的风险。
3. 很新的 [ELITE: Evaluation-Free Recursive Self-Improvement for Coding Agents](https://arxiv.org/abs/2611.21056)，arXiv 于 2026-11-17 发布。它在同一 parent 上探索多个聚焦改进，再整合互补机制；作者报告在其 60 题 SWE-bench Pro 设置中，ELITE 从 60.0% 到 85.6%，DGM/HGM 分别为 86.7%/88.3%，且演化循环中不使用候选任务结果。Sigma 可借鉴多候选机制探索，但仍需要冻结任务集做最终质量评估；evaluation-free 不等于免验证。该工作很新，属于作者报告，尚不能视为 Sigma 的可复现收益。
4. [More with Less: An Empirical Study of Turn-Control Strategies](https://conf.researchr.org/details/icse-2026/icse-2026-research-track/208/More-with-Less-An-Empirical-Study-of-Turn-Control-Strategies-for-Efficient-Coding-Agents) 研究 turn 分配和延长。它支持“按进展续跑”，不支持无条件加轮数。Sigma 应沿用自适应 continuation 规则：先检查源码进展和目标测试证据。
5. [Anthropic: Demystifying evals for AI agents](https://www.anthropic.com/research/demystifying-evals-for-ai-agents) 强调 Agent 评测要结合任务环境、工具、多轮轨迹和最终 outcome；任务需要明确成功条件，并审查 grader/任务本身的问题。
6. 评测集本身也要审计。OpenAI 对 Verified 抽查 138 题后报告，至少 59.4% 的审查题存在会拒绝功能正确提交的测试问题；之后对 Pro 的自动审查标记 27.4% 题目、人工标注发现 34.1% 有问题，并估计约 30% 任务有缺陷，撤回了此前推荐 Pro 的建议。因此不能只换公共 benchmark；报告应保留 gold positive control、empty-patch negative control、任务有效性与 task-level 审计信息。

## 和已有计划的关系

- 本文是 RSI 候选生成/选择专项计划，不替代[简历量化证据计划](../resume-metrics-plan.zh-CN.md)。其中 Spec/验收契约 A/B 是质量效果实验，RSI 是提出候选机制的路径；归档的旧 trace 可立即用于提出改进假设。
- 当前工具迭代说明见[工具与工作流扩展迭代 v1](../../docs/SELF_IMPROVEMENT.md)。它是静态检查、隔离运行、审阅后启用的第一版，不具备自动进化或自动晋级。
- 不修改你正在开发的新 trace schema/采集器；但这不妨碍 RSI 现在分析已有归档 trace。未来新格式只需接入同一个分析记录格式。

## 报告限制

本文件是基于仓库评测档案和公开论文/文章的计划，不是新 benchmark 实测结果。当前 40/50 由不同时期的模型、工具、Skills、Memory 和预算累计而成，不能作为 RSI 前测分数。因果结论须等条件冻结后由 baseline/candidate 配对实验得出。
