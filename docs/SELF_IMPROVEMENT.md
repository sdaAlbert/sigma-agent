# Sigma RSI 与扩展迭代

Sigma 的 RSI 第一版使用 Go 实现，入口是 `go run ./cmd/sigma-rsi --config <run.json>`（或构建 `cmd/sigma-rsi`）。它把旧运行轨迹、候选生成、构建/验证、单题解题、官方评分和候选选择连成一次可归档运行。它不会直接改主工作区：从当前工作区的 tracked 与普通未跟踪源码创建隔离副本，同时排除 `evals/`、`archive/`、`var/` 和运行日志，并在副本里初始化新的 Git 仓库，不携带原仓库历史。

每轮会在 `.sigma/rsi-input/evidence.md` 提供跨任务脱敏聚合：工具调用/错误总量及按工具统计；不会把目标 task ID、单题 trace、文件路径/hash、任务正文、工具参数、代码编辑内容或 evaluator 详细输出交给优化器。内部 `corpus.json` 和 manifest 保留审计路径/hash，但不会复制到 candidate 工作区。优化器可参考仓库中整理的一手 RSI 论文与通用框架资料，并修改 Go runtime、prompt、工具、workflow、Skill、上下文/恢复策略或其他 harness 部件。单题解题进程只收到 issue 和干净任务 checkout；历史同题 trace 与 patch 不进入解题 Agent。配置的 evaluator 命令只能在候选 hash 冻结并保存解题 patch 后运行。

Runner 将阶段写入 `manifest.json`，包括 trace ingestion、候选生成、候选验证、任务运行和官方评分。中断时保留 candidate、session/run 输出、patch、任务 checkout 和镜像；`incomplete` 不当作解题失败。完成后根据 evaluator 的数值/布尔字段自动标记候选是否超过历史分数。此 v1 每次运行生成和评估一个候选，不自动把候选合并进 Sigma 主工作区；想继续 RSI 时要从选中的候选另开下一次运行。

扩展生态仍是候选改进的一类方式：Agent 可以在候选包中新增/修改工具或 workflow extension，使用 Go Runtime 提供的静态校验入口检查。Sigma 核心和工具生命周期由 Go 管理；JS workflow extension 在 Node.js 宿主中运行；简单可复用命令可通过 `sigma.tools` 声明。

这不是 Sigma 在当前会话里动态改写并注册自身工具。Agent 可以像修改普通代码一样编辑扩展文件，但当前运行中的工具注册表不会热更新；候选只有在审阅、安装/启用并重新启动 Sigma 后才会进入新运行。候选扩展代码可能以用户权限执行，因此静态校验与实际执行分开。

## RSI 单题运行

从 Sigma 仓库根目录启动，使用[示例配置](../evals/planned/rsi-run-config.example.json)填写本地路径。需要准备历史 trace、题目正文、干净的任务 checkout、Sigma 父版本二进制、求解配置，以及候选构建和评分命令。构建和评分命令来自配置文件。

按[评测协议](../evals/swebench-verified-mini/benchmark-protocol.md)预先准备生成候选和解题各自使用的命令镜像，以及官方评测镜像。候选生成可启用 DeepSeek 官方搜索。runner 为解题阶段写出 `solver-config-offline.json`，在 Docker 中关闭外部网络，同时关闭搜索和 MCP。

```powershell
go run ./cmd/sigma-rsi --config .\var\rsi\pilot\run.json
```

runner 在 `artifact_root` 下为每次运行创建 `rsi-<run-id>` 目录，保存 trace 汇总、候选改动、各阶段日志和评分记录。官方评测输入由父级运行器管理，与候选工作区隔离。

[已通过的 #8035 试点](../evals/planned/rsi-pilot-20261123-results.zh-CN.md)记录了官方评分和人工恢复过程。[#9461 试跑](../evals/planned/rsi-pilot-20261124-results.zh-CN.md)在生成解题补丁前中止。

## 手工工具扩展校验

1. 明确一个工具层问题和使用场景：工具缺失、Schema 不准确、命令封装不合适，或 JS 工作流缺少必要行为。RSI runner 可从旧 trace 计算跨任务统计，优化器只收到聚合证据；新 trace schema 仅影响未来采集，不阻塞历史轨迹分析。
2. 在独立分支、worktree 或明确隔离的候选目录修改包。保留现有工作区改动；不要直接覆盖已安装并正在使用的扩展。
3. 候选包要么声明 `sigma.tools` 命令工具，要么声明 `pi.extensions` / `extensions/` 下的 JavaScript 扩展。工具需提供明确 JSON Schema、工具描述、副作用标注和可理解的错误语义。JS 扩展可使用 `sigma.registerTool`、`sigma.registerCommand` 与生命周期钩子。
4. 用 Go 原生检查器做静态校验：

   ```powershell
   sigma-agent --validate-extension-package .\path\to\candidate-package
   ```

   从源码仓库使用时，先构建 `cmd/sigma-agent`，再对候选目录执行该命令。校验器检查 package manifest、`sigma.tools` 声明和 Schema，并通过 `node --check` 检查 JS/MJS/CJS 语法。它**不会导入或执行候选扩展代码**，也不会启动命令工具。TypeScript 扩展必须先编译为 JavaScript。
5. 完成静态校验后，在受控、可丢弃的测试仓库/任务中加载候选并运行预先定义的场景。检查模型是否选中该工具、输入是否符合 Schema、运行结果/失败处理是否正确、工作区副作用是否符合声明。语法检查不能证明工具行为正确。
6. 记录候选 revision、验证场景、实际结果、失败案例、调用成本和回归风险。对比基线时保持模型、任务、prompt/Skills、配置和环境一致；没有对照就标为探索性结果。
7. 人工审阅并决定是否安装或启用候选，然后重新启动 Sigma 验证新运行能否发现扩展。流程不会自动安装、热加载、提交或发布。

## 扩展类型如何选择

| 候选类型 | 适用情况 | 迭代校验 |
| --- | --- | --- |
| `sigma.tools` 命令工具 | 已有 CLI/脚本可复用，输入输出可由 JSON stdin/stdout 表达 | Go 检查声明与 Schema；实际命令只在受控运行中执行 |
| JS workflow tool | 需要事件钩子、多个步骤编排或 JS 逻辑 | Go 检查包结构和 JS 语法；场景评估验证实际行为 |
| MCP adapter/server | 工具由独立服务提供或需要跨进程协议 | 单独验证服务和 MCP 工具声明；不把它伪装成本地扩展 |
| Skill | 需要给 Agent 可检索的指导、约束和参考资料 | 评估指导是否被正确检索/执行；Skill 本身不是可执行工具 |

命令工具和 JS workflow tool 是同一扩展注册路径的两种 handler：元数据进入同一注册表、检索与权限执行生命周期；它们不必被强行改成同一种实现。

## 当前能力与边界

- Go CLI 静态检查本地候选包的 manifest、`sigma.tools` Schema 声明以及 JavaScript 语法，不执行候选代码。
- Agent 可以在工作区编辑候选 package manifest、JS handler 和命令脚本，并用 `run_command` 调用检查器。
- 运行时扩展在每次运行启动时加载；当前没有热插拔或安全沙箱。运行候选代码仍要按信任边界处理。
- v1 不自动从 trace 生成假设、不自动生成扩展代码、不自动安装/晋级。trace 分析等新的 trace 格式确定后再接入。
