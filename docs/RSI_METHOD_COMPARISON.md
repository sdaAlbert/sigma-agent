# RSI 方法对照与 Sigma 单题试点

**研究截止：2026-11-21。** 本文只依据论文、OpenReview 与作者公开代码入口；论文中的成绩和成本均是作者在其模型、任务子集、运行配置下报告的结果，不是 Sigma 的预期成绩。

## 公开方法对照

| 方法 | 自我修改单位与搜索 | 如何选候选 / 是否用下游评测 | 确定性门槛 | 训练、选择与留出 | 论文报告的预算与结果 |
|---|---|---|---|---|---|
| **SICA** (Robeyns et al., 2025) | 一个自我修改 Agent 同时承担求解与改进；从现有 agent 代码、结果与改进记录中继续修改，整体更接近 best-so-far 迭代。 | 每轮先评估 agent，再由当前最佳版本生成下一版；下游任务得分直接指导保留方向。不是多分支长期档案搜索。 | 有运行安全措施及监督；论文不是以一套严格的候选编译/协议 gate 为核心。 | 使用 SWE-bench Verified 固定随机 50 题作为迭代评估集；文中没有另设这 50 题之外的 RSI 选择集与最终独立 SWE-bench 留出集。 | 作者报告该子集由 17% 提升至 53%；一次 meta-improvement 可能约一小时。论文也报告 LiveCodeBench 和合成 Agent 基准结果。见 [论文](https://arxiv.org/abs/2504.15228) 与[作者代码](https://github.com/MaximeRobeyns/self_improving_coding_agent)。 |
| **DGM** (Zhang et al., 2025/2026) | 修改整个 coding-agent scaffold；每个变体成为档案树中的节点。按表现与子节点数等因素抽样父节点，允许从旧分支继续探索。 | 每个新 agent 都在下游编码任务上评测；有效候选加入累计档案。论文指出低分“踏脚石”也可能成为后续有用祖先。 | 候选至少要成功编译并保留修改代码库的能力，才进入档案；不满足则丢弃。 | 迭代期间使用 SWE-bench/Polyglot 评测信号；文章主结果不是用完全不相交的选择集和测试集。 | SWE-bench 跑 80 次迭代，Polyglot 也是 80 次；单次 SWE-bench DGM 估算约 $22,000，基线约 $10,000。作者报告 SWE-bench 20→50%；Polyglot 全集 14.2→30.7%。见 [论文](https://arxiv.org/abs/2505.22954) 与[作者代码](https://github.com/jennyzzt/dgm)。 |
| **HGM** (Wang et al., ICLR 2026) | 同样是 agent 修改树；搜索动作既可扩展一个节点，也可给某个已有节点增加一次 agent-task 评估。 | 用后代表现估计 clade metaproductivity（CMP），再用 Thompson sampling 选扩展节点，并自适应分配评测；不是只贪心挑当前分数最高的版本。 | 沿用可执行 Agent 与任务评测要求；它的核心贡献是搜索/评测资源分配策略，而非新增一个全面语义正确性 gate。 | 评测信号参与 CMP 和选择。作者以 SWE-Verified-60、Polyglot 做迭代比较；另报告跨数据集/模型迁移到 SWE-bench Lite。跨集迁移是独立检验，但同一 benchmark 内仍有选择信号。 | 各方法最多 800 次 benchmark task evaluations。作者报告 SWE-Verified-60 上 HGM 56.7%，且相对 DGM 用 2.38 倍更少 CPU 小时；SICA 在 360 次评估后反复遇到上下文长度错误。见 [ICLR 2026 论文](https://openreview.net/forum?id=T0EiEuhOOL) 与[作者代码](https://github.com/metaauto-ai/HGM)。 |
| **ELITE** (Ren et al., 2026-11-16 预印本) | 每代提出多个有针对性的改进假设；K 个候选从**同一父版本**独立实现，再分析候选实现中的互补、重复、冲突机制，并把可组合机制重新实现为一个后代。 | RSI 循环不看候选下游任务分数或解题轨迹；根据源码机制兼容性整合，而不是按 benchmark 得分选一个 child。最终性能仍需外部评测。 | 两级脚本 gate：探索候选检查 patch 非空、编译、导入、工具加载、修改范围和依赖部署；集成结果再做结构/部署检查和工具协议及主流程 smoke test。失败则拒绝 child、沿用父版本。作者消融显示移除确定性 gates 后性能明显下降。 | 作者用 60 个 SWE-bench Pro 任务作演化比较；Verified 和 Polyglot 各 50 个任务，只在演化后作迁移评估，从未给演化提供反馈。注意 Pro 子集在演化后也被评测，因此这是“无候选结果反馈”的方法，不是严格意义上所有最终评测都完全隔离。 | DeepSeek 主配置 T=10 代、K=7、8 workers、每阶段 1800 秒；对照 HGM 的下游评测预算约 800 次。作者报告 Pro 初始 60.0%→ELITE 85.6%，DGM 86.7%、HGM 88.3%；ELITE 候选任务评测为 0，Verified/Polyglot 迁移分数 73.3%/69.3%。均为作者配置结果。见 [论文](https://arxiv.org/abs/2611.21056)。 |

### 相关的新工作：预算内先给 diff 打分

Darzi et al. 的 *Recursive Self-Improvement on a Budget: Scoring Code Edits Before They Run* (2026-10-21) 提出在扩展候选前，基于父 agent 的 steering split solve rate 和 diff 的八个特征训练线性 readout，对候选 edit 排序；保留四节点档案，并在独立 held-out HumanEval+/Polyglot 任务上报告结果。每次实验以 16 个 fit 实例上的 96 个校准 edit、48 个 HumanEval+ steering 实例或 64 个 Polyglot steering 实例建 readout；另外各留出 100/145 个实例做最终评估。它对 Sigma 的启发是**把进化选择信号与最终报告集分开，并显式对照固定预算**，但其任务是函数级代码生成，不直接证明对 SWE-bench 仓库修复有效。见[论文](https://arxiv.org/abs/2610.29121)。

## 对 Sigma 的判断

这些工作都不是“让 Agent 看一份自己的失败记录，然后直接改代码”这么简单。它们的实验对象是可版本化的**Agent scaffold/实现**；外层 RSI 控制候选生成、隔离、评测/门槛、档案、候选晋级和预算。SICA 是顺序迭代；DGM/HGM 增加分支档案和候选搜索；ELITE 把候选选优从下游得分改成实现机制的检查与组合。

Sigma 不必一开始完整复刻 DGM/HGM 的数百次任务评估。对当前目标，ELITE 的候选隔离与确定性门槛，加上 DGM 的父子 lineage/保留失败候选记录，是成本更低也更可审计的起点。只跑一题可以检查闭环是否真的执行完，不能证明 RSI 提高了泛化能力；要声称能力提升，仍需后续在多个未参与改进决策的任务上冻结版本后评测。

## Sigma 单题 pilot：建议协议

目标限定为**验证 RSI 闭环与“不直接抄目标题答案”的约束**，不是宣称基准提升。

1. **锁定改进输入。** 给 RSI 候选 Agent Sigma 源码、通用架构文献，以及此前运行日志中经过脱敏/归纳的通用失败模式（例如工具参数协议失败、上下文压缩失效）。排除目标题 ID、问题文本、仓库名/源码、评测器输出、参考 patch、目标题解题 trace，以及任何包含这些内容的摘要。
2. **允许受控的通用网络研究。** 网络用于查阅公开方法论文、通用 Agent 框架文档和非目标仓库的通用设计；不向搜索或网页工具提供目标题名称、issue 文本、仓库/文件标识。更稳妥的做法是离线预先准备允许的论文和文档，并对搜索域/URL 做 allowlist。仅靠 system prompt 写“不要抄答案”不足以构成可验证约束。
3. **候选在独立副本中改 Sigma。** 固定父版本 commit/hash，创建隔离 candidate 工作目录；模型只能改 Sigma 自身，不挂载目标 benchmark checkout，也不能访问 target evaluator/ref patch。保存每次候选 prompt、工具调用、diff、日志及父子关系。
4. **执行确定性 gate。** 至少检查：Go 格式与编译、对应单测/工具协议 smoke test、配置/schema 加载、允许修改范围、diff 非空、无新增目标题特定字符串/路径；失败就保留父版本并记录失败原因。Gate 证明可运行，不证明更强。
5. **冻结候选后才做一题求解。** 记录候选 hash/config，再由全新 Sigma 进程在干净的目标题 checkout 上运行；任务执行配置关闭 web search 和容器网络。官方 evaluator 独立评分，只把最终分数交给实验记录者，不能返回给已经结束的候选改进过程。
6. **结论标注为 pilot。** 报告闭环各阶段是否成功、改动归因、gate 结果、目标题最终结果、运行/Token/耗时与有效性。单题成功只说明此工作流在该题跑通，单题失败也不能归因于 RSI 机制无效；不得把它表述成稳健提升。若想比较候选对该题的提升，必须先明确会形成单题选择偏差，并把该分数与之后的 held-out 任务分开。

### 关于历史 traces

已有 trace 可以作为 RSI 的输入，但先做**按需提取、脱敏与目标隔离**，不需要为了让 RSI 开始而重跑全部历史任务。可抽取模型/工具协议错误、重试后是否恢复、调用耗时、截断情况、上下文溢出等跨任务信号；要用于本次题目的改进上下文时，剔除目标题及相同仓库/issue 的细节、patch、评测器反馈和可反推出答案的内容。保留 trace 的来源、筛选规则和 hash，使“不使用答案”的约束可审计。

## 参考文献（均为一手来源）

- Robeyns, Szummer, Aitchison. [A Self-Improving Coding Agent](https://arxiv.org/abs/2504.15228), arXiv:2504.15228, 2025.
- Zhang et al. [Darwin Gödel Machine: Open-Ended Evolution of Self-Improving Agents](https://arxiv.org/abs/2505.22954), arXiv:2505.22954, version 3, 2026.
- Wang et al. [Huxley-Gödel Machine: Human-Level Coding Agent Development by an Approximation of the Optimal Self-Improving Machine](https://openreview.net/forum?id=T0EiEuhOOL), ICLR 2026.
- Ren et al. [Evaluation-Free Recursive Self-Improvement for Coding Agents](https://arxiv.org/abs/2611.21056), arXiv:2611.21056, submitted 2026-11-16.
- Darzi, Balija, He. [Recursive Self-Improvement on a Budget: Scoring Code Edits Before They Run](https://arxiv.org/abs/2610.29121), arXiv:2610.29121, 2026.
