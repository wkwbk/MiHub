# MiSub 黄金测试夹具（Golden Fixtures）

本目录存放由当前线上 TypeScript 引擎（`@misub/core` 与 `functions/modules/subscription`）直接导出的确定性黄金测试夹具，用于在 **Phase 2 纯 Go 重写期间通过标准 `testing` 包进行 1:1 行为零漂移回归验证**。

---

## 一、夹具文件清单

| 文件 | 覆盖范围 | 顶层核心字段 |
|---|---|---|
| `uri-parse-serialize.json` | 全支持协议（18 种规范协议 + 6 种别名）的 URI 解析、`NodeIR` 标准化、重新序列化、`ClashProxy` 转换、非 URI 文本提取与 SS2022 校验 | `cases[]`, `nonUriExtractions[]`, `ss2022Validation[]` |
| `operators.json` | 现代算子流水线（filter/rename/dedup/sort/script）、旧版 `---`/`keep:`/`proto:` 过滤、旧版 6 阶段转换管道、受限表达式 DSL | `operatorChainCases[]`, `legacyFilterCases[]`, `legacyTransformCases[]`, `dslExpressionCases[]` |
| `client-outputs.json` | 全目标客户端格式（Clash/Mihomo、Stash、Proxies-Only、Multi-Socks+Relay、Sing-box 1.12/1.14、Shadowrocket `.conf` & 节点列表、Base64、纯文本、Surge v4、Loon、QuanX、Egern） | `sampleNodes[]`, `cases[]` |

---

## 二、JSON Schema 约定

所有夹具文件遵循统一的确定性信封结构（**不包含任何时间戳或随机 UUID**）：

```json
{
  "schemaVersion": 1,
  "generator": "scripts/export-golden-fixtures.ts",
  "coreVersion": "2.9.3",
  "category": "uri-parse-serialize | operators | client-outputs",
  "caseCount": 49
}
```

### 各用例结构说明
1. **`uri-parse-serialize.json`**:
   - `cases[]`: `{ id, description, protocol, input, expected: { parsedIR, serializedUrl, clashProxy } }`（非法输入三者均为 `null`）。
   - `nonUriExtractions[]`: `{ id, description, format, input, expectedUrls }`。
   - `ss2022Validation[]`: `{ id, description, input, expectedValidate, expectedFix }`。
2. **`operators.json`**:
   - `operatorChainCases[]`: `{ id, description, inputNodes, operators, context, expectedNodes }`。
   - `legacyFilterCases[]`: `{ id, description, inputNodes, excludeText, expectedNodes }`。
   - `legacyTransformCases[]`: `{ id, description, inputNodes, transformConfig, context, expectedNodes }`。
   - `dslExpressionCases[]`: `{ id, kind: "expression" | "template", input, context, expected }`。
3. **`client-outputs.json`**:
   - `cases[]`: `{ id, description, targetFormat, generatorApi, inputNodes, options, expectedOutput }`。

---

## 三、重新生成与确定性校验命令

在仓库根目录执行：

```bash
node scripts/export-golden-fixtures.ts
```

连续执行两次并比对所有 `.json` 的 SHA-256 应完全一致，确保无时间/随机抖动。

---

## 四、Phase 2 Go `testing` 集成建议

1. **Struct 反序列化**：在 Go 测试中使用 `encoding/json` 读取 `../../testdata/golden/*.json`。注意 `NodeIR` 存在动态扩展字段（如 `protocolParams`、`xhttpOpts`），建议用强类型结构 + `Extra map[string]any` 并配合深度等价断言。
2. **YAML / JSON 文本比对策略**：
   - **Plain / Base64 / Surge / Loon / QuanX / Shadowrocket 文本**：优先做逐行等价或规范化空行后断言。
   - **Sing-box JSON**：反序列化为规范化 JSON AST 进行结构等价断言（避免 `map` 键顺序差异导致误报）。
   - **Clash / Egern YAML**：使用 `yaml.v3` 解析为结构后做等价断言，**同时单独校验关键序列化不变量**（如 `2` 空格缩进、不折行、XHTTP `download-settings` 中显式空字符串 `servername: ""` 与 `public-key: ""` 不被 `omitempty` 吞掉）。
3. **正则兼容**：Go 测试遇到算子中的负向先行断言（如 `(?!...)`）或反向引用时，应使用 `github.com/dlclark/regexp2`（带超时）验证而非标准库 `regexp`。
