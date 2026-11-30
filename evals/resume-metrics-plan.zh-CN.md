# Sigma 简历量化证据：测试与数据整理计划

日期：2026-11-20

## 目标

产出能够写进简历的**同口径前后对照数据**，证明 Sigma 的架构设计与迭代带来了什么变化。目标不是再汇总功能列表，也不是把不同模型、Skill、Memory 和续跑条件的历史成绩拼成一个提升率。

简历最终应能写出如下结构，而不是预先填入未经测试的数字：

> 针对【具体瓶颈】实现【架构/运行时机制】，在【固定任务集或负载】上将【主指标】从 X 提升至 Y（+Z 个百分点 / 倍），同时【成本或可靠性指标】变化为……

## 现有证据盘点

| 想证明的能力 | 仓库已有数据 | 目前能否写提升幅度 |
|---|---|---|
| 代码任务成功率 | SWE-bench Verified Mini 50 题历史累计 40 题 resolved；运行条件混合 | 否。没有同配置、同任务集的前后对照 |
| Agent 工作流与任务记忆 | 有 `record_change_contract`、BM25/Qdrant 检索和 Skills；历史轨迹可统计工具调用 | 否。没有开关单一能力的配对评测 |
| 长任务恢复 | 有会话快照、恢复、取消、续跑及历史中断案例 | 否。没有统一故障注入样本和恢复成功率 |
| 异步任务服务 | 有本地 HTTP/SSE 服务、并发 worker 与任务队列 | 否。没有吞吐、并发、排队延迟或错误率压测 |
| Docker 隔离 | 命令进程可运行于 Docker；工作区挂载可写，文件/Git 工具仍由主机执行 | 不能据此称为完整 Agent 沙箱，也没有隔离通过率测试 |
| 模型调用成本 | 运行记录有 token 与部分 cache-read 计数 | 个别运行可报告实测值；尚无同配置前后成本对照 |

现有 40/50 只保留为**历史累计参考值**，不作为任何新实验的对照组。已有的单题重跑差异条件混杂，不用于计算功能带来的成功率或 token 提升。

## 实验优先级

### 实验 1：Spec/验收契约工作流对任务成功率的影响

这是最贴近 Sigma 编码 Agent 核心架构、也最可能形成简历主数据的一项。

- **A 组：**当前默认 issue-only 工作流。
- **B 组：**在代码修改前要求 Agent 记录验收行为、负责代码层/数据流和对应测试；修改后检查目标测试与 diff。
- **任务：**从固定 50 题 Mini 集中选 30 题做先导配对评测，覆盖 Django/Sphinx、历史 resolved/unresolved 和不同 F2P 数量；先导结果方向明确后，再扩到全 50 题确认。
- **固定条件：**相同模型及版本、runtime build、issue 文本、Skill 快照、Memory 快照、预算、命令/评测镜像、网络策略和官方 evaluator。每题 A/B 使用独立干净 checkout 与 session，随机运行顺序。
- **主指标：**官方 resolved rate、F2P 全通过率、P2P 回归率。
- **成本指标：**input/output tokens、cache-read tokens、工具调用数、Agent wall time、官方评测耗时。
- **过程指标：**契约覆盖的验收条件比例；最后一次源码编辑后是否有目标测试与 diff；是否修改了 benchmark-owned tests。
- **报告方式：**同时报 A/B 分子分母、百分点差、每题胜/负/平，以及配对 bootstrap 95% 区间。主分析按官方 resolved；不能把 F2P 测试个数当作独立任务数。

### 实验 2：任务记忆对跨任务效率/成功率的影响

- **A 组：**Memory 关闭。
- **B 组：**Memory 开启，使用实验开始前冻结并哈希的同一份项目记忆；清除当前测试 issue 的答案、patch 和专属提示，防止答案泄漏。
- **任务：**先选 20–30 个同仓库任务。每个任务使用相同的模型、Skill、prompt 和预算，运行 A/B 配对 session。
- **主指标：**resolved rate、tokens/task、wall time/task。
- **检索有效性：**记录 query、返回事实 ID、人工盲审相关性、Agent 是否在后续分析/编辑/测试中使用该事实。分别报告 recall/relevance 和最终质量，不以“Memory 开启”或“发生一次查询”代替收益。
- **结果用途：**只有质量或成本有稳定改善时，简历才写记忆机制带来的提升；否则只描述实现能力，不写效果数字。

### 实验 3：恢复能力与长任务可靠性

- **负载：**使用固定脚本模型响应和小型代码任务，避免真实模型随机性掩盖 runtime 行为。
- **注入点：**模型流中断、工具调用已发出但结果未保存、写入后进程退出、上下文压缩边界、服务进程重启。
- **样本量：**每个注入点至少 20 次，总计至少 100 次；每次从干净初始状态运行。
- **指标：**成功恢复率、恢复后任务状态一致率、丢失的已完成工具结果数、重复执行的有副作用操作数、恢复耗时 p50/p95、恢复后测试通过率。
- **对照：**当前实现与待评估的 runtime build；相同注入脚本和任务状态。除非实现支持，不能承诺外部服务操作 exactly-once。
- **可写简历格式：**“在 N 次故障注入中恢复成功 X 次，状态一致率 Y%，恢复延迟 p95 Z 秒。”

### 实验 4：异步任务服务吞吐与延迟

- **目的：**为服务架构提供独立于解题质量的容量数据。HTTP 请求 RPS 与完成代码任务数/分钟是不同指标，分开测量。
- **阶段 A（服务开销）：**用 mock provider 与确定性短任务测试 HTTP/SSE、持久化队列和事件回放；并发度 1、2、4、8、16、32，逐级升压。
- **阶段 B（端到端任务）：**用冻结模型/响应或可复放的模型 fixture，测任务入队至完成的吞吐与排队影响；如真实模型成本不可承受，则只报告服务层，不推断真实解题吞吐。
- **每档记录：**并发数、完成数、tasks/min、API 请求 RPS、入队/排队/执行耗时 p50/p95、失败/重试率、事件丢失率、CPU/内存峰值。
- **重复：**每个负载档至少 3 次、每次预热后运行固定时长；记录硬件、Go build、Docker 版本与配置。
- **安全边界：**服务当前是单进程本地原型。压测结果只能描述该 build/主机上的容量，不能表述为分布式生产级吞吐。

### 实验 5：Docker 命令隔离边界

- 先定义安全断言：命令容器能访问哪些挂载目录、是否联网、能否提权/访问宿主机设备、资源限制是否生效。
- 对每个断言构造正例和越界尝试，记录允许/拒绝结果、审计日志与宿主机状态变化。
- 由于 Sigma 的文件读写与 Git 工具目前由主机进程执行，这项实验只能评价**命令执行隔离**。要证明“完整 Agent 沙箱”，需先将文件和 Git 能力也纳入隔离边界，再重新测试。

## 数据采集与归档

每个实验臂每个任务一行，至少记录：

`experiment_id, arm, task_id, repeat, runtime_commit/build_hash, model/version, prompt_hash, skill_hash, memory_snapshot_hash, config_hash, task_image_digest, evaluator_digest, network_policy, turns, tool_calls, input_tokens, output_tokens, cache_read_tokens, wall_time, candidate_patch_hash, raw/source_only, agent_verification, evaluator_errors, F2P_pass/total, P2P_pass/total, resolved, interruption_type, recovery_result`。

- 运行中的日志、诊断、临时文件按现有约定放在 `go-runtime/var`。
- 有效实验完成并复核后，将计划、冻结配置、明细 CSV/JSONL、汇总和图表归档到 `coding-agent-harness/archive`。
- 无效环境、provider 中断和未评分运行单独标记，不混入 unresolved 分子；保留原始轨迹和候选 patch。
- 每次报告同时列分母、排除项和归因边界；禁止只报提升百分比。

## 执行顺序与停止标准

1. 先做实验 1 的 30 题先导配对，确认流程能稳定运行、两组配置只差目标变量。
2. 若先导数据支持改善且成本可接受，再扩到 50 题；若无改善或出现明显回归，先分析失败，不继续扩大模型调用。
3. 并行准备实验 3 的故障注入脚本；它成本较低，能为“可恢复长任务”提供可靠性指标。
4. 实验 2 单独评估 Memory；实验 4 在确认异步服务是简历重点后再做服务压测。
5. 实验 5 在隔离边界未覆盖主机文件/Git 工具前，只生成 Docker 命令环境的边界结论，不写完整沙箱能力。

简历只使用完成并归档的受控结果。推荐最终表达模板：

> 将【功能】引入【任务/服务流程】，在相同【N 题 / N 次注入 / 并发档位】对照中，将【指标】从 A 提升至 B（+C 个百分点 / 延迟降低 D% / 恢复成功率 E%）；token、耗时、回归率为……。

## 已核对的仓库数据来源

- SWE-bench Verified Mini 的 50 题累计状态、逐题评测和实验限制：`evals/swebench-verified-mini/evaluation-results.zh-CN.md`、`experiment-method.md`。
- Runtime 迭代及运行案例：`docs/SIGMA_CODING_AGENT_ITERATION_HISTORY.md`。
- Runtime 和 Docker 当前能力边界：`docs/PROJECT_STATUS.md`、`docs/DOCKER.md`。
- 轨迹工具调用盘点：`archive/benchmarks/swebench-verified-mini/agent-trace-evaluation-report-2026-11-16.md`。
