# RSI #8035 试点结果（2026-11-23）

## 官方结果

**已完成、有效、resolved。** SWE-bench 官方 evaluator 对 `sphinx-doc__sphinx-8035` 返回 `resolved=true`：F2P 1/1、P2P 2/2、评测错误 0。题目基线为 `5e6da19f0e44a0ae83944fb6ce18f18f781e1a6e`。

候选实现了 `:private-members:` 的显式成员列表，支持像 `:members:` 一样选择指定私有成员。官方 source-only patch 包含 `CHANGES`、autodoc 文档和 `sphinx/ext/autodoc/__init__.py`，详见[逐题最终判定与完整归档](../../../archive/benchmarks/swebench-verified-mini/runs/batch-rsi-20261123-sphinx8035/attempt-20261123-meta-web/final-adjudication.json)。

## 运行条件与恢复

- RSI run：`165983e7f974763c`；求解 session：`7083570c-cf79-442a-ab08-f4b3ab221b05`。
- RSI 研究阶段使用 MiniMax M3 和通用联网搜索，未搜索题号、issue、仓库答案或参考补丁。求解阶段使用 DeepSeek Flash，关闭 web search、容器网络和 GitHub MCP。
- 官方评测前，候选构建、`go test ./...` 和 `--help` smoke check 通过；更正 RSI 生成的测试断言后，聚焦 Sphinx 测试为 **3 passed, 62 deselected**。更正只改测试夹具/断言，没有修改候选生产代码。
- 这不是全自动端到端成功：原 runner 因 diff 收集器未计入新建的未跟踪 Go 回归测试，误报 `candidate_generation_failed`。候选被保留后经人工恢复和验证再送官方评测；原始失败 manifest 仍保留在归档中。

## 结论边界

这是一个 RSI 候选解出的有效单题 pilot，说明该候选最终通过了 #8035 的官方测试；人工恢复意味着它没有验证全自动 RSI 闭环。单题成功不能证明 RSI 一般性提升，也不能将结果单独归因于 RSI 机制。后续 #9461 尝试在求解阶段中止、没有评分，见 [2026-11-24 记录](rsi-pilot-20261124-results.zh-CN.md)。
