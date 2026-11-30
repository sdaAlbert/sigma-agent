# RSI 单题试跑记录（2026-11-24）

前一轮 #8035 已由 RSI 候选通过官方评测，见 [2026-11-23 试点记录](rsi-pilot-20261123-results.zh-CN.md)。

## 状态

**invalid/incomplete，无官方评分。** 这次运行验证了候选生成、确定性检查和隔离求解的部分流程；Sigma 在 #9461 第 64 回合、70 次工具调用时仍在分析代码，用户随后要求停止。任务 checkout 没有 tracked 源码改动，没有运行官方 evaluator，因此不能记为解出或未解。

## RSI 候选

- RSI run：`fc193f070e753958`；父版本：`fa48d52123da6516ebb52a87579c121987cb2d20`。
- 改进输入来自 35 个历史任务的脱敏聚合统计（工具错误/恢复和调用情况），未向候选提供 issue 文本、任务答案、参考补丁或隐藏测试。
- 候选生成使用 DeepSeek V4 Pro Thinking；联网研究经 DeepSeek 官方 Search API，查询为通用工具可靠性研究，没有包含题号、仓库或 issue 内容。联网仅在 RSI 阶段开启。
- 事后核对发现，当时生成候选的命令模式仍为 `host`，且配置的 MCP 与 workflow extensions 也可用；52 条工具授权记录中没有任务 ID、任务 worktree 路径或 `swb5` 路径命中，所有已记录 shell 命令都在候选目录内，搜索审计也只有两条通用查询。但 host 模式理论上可读取候选目录外的兄弟 `manifest.json` 与任务缓存，MCP/workflow tools 也可能在候选容器外运行，因此无法声称这轮的文件系统隔离已被强制保证。后续 runner 已改为 Meta 命令使用预热 Docker image、workspace scope，并禁用任意配置的 MCP servers、workflow extensions 与 host command tools；专用 GitHub MCP、Skills 和官方 Search API 保留。
- 候选方向是修复 `edit_file` 对 CRLF 文件的精确匹配失败：归一化比较换行，并将匹配位置映射回原始文本；新增 CRLF 匹配、未命中和歧义匹配测试。候选补丁 SHA-256：`4f1c6232f6786659d8a5d7a65543b9fc9df7c5f1f985252529f52425613579fc`。
- 首次候选门槛误报：Windows Git 将行尾警告写入 stderr，runner 用 `CombinedOutput` 把警告混入 NUL 分隔的文件列表，导致回归测试识别失败。修复为分别读取 stdout/stderr，并增加回归测试；`go test ./...`、工作区聚焦测试、`go vet ./internal/workspace`、构建和 `--help` smoke check 均通过。

## 离线求解与边界

- 测试题：`sphinx-doc__sphinx-9461`，基线 `939c7bb7ff7c53a4d27df067cea637540f0e1dad`。
- 求解器：DeepSeek V4 Pro。Web Search、GitHub MCP、workflow extensions 均关闭；Shell 在预热 command image 中以无外网容器运行。
- 停止时为 64/128 回合、70 次工具调用；没有 tracked 任务 diff，也没有官方评分。
- 之后按用户要求清理了两张任务镜像和两个临时 worktree；归档轨迹、预检记录、RSI 候选补丁及共享 SWE-bench 缓存保留。详细记录：[完整任务归档](../../../archive/benchmarks/swebench-verified-mini/runs/batch-rsi-20261124-two-task/sphinx-doc__sphinx-9461/rsi-continuation-02/run-record.json)。

## 结论限制

本次只说明 RSI 候选生成和本地代码检查能够运行到候选阶段。求解在任务实现前中止，不能说明 CRLF 改进是否提高了 SWE-bench 成功率；也不能把候选测试通过解释为 #9461 通过。后续若重启，应使用新的 run ID 和干净环境，不覆盖本记录。
