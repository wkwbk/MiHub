# MiHub 黄金测试夹具（Golden Fixtures）

本目录存放由核心订阅与转换引擎（`internal/core` 与 `internal/subscription`）使用的确定性黄金测试夹具，用于在标准 Go `testing` 套件中执行 **1:1 行为零漂移回归验证**。

---

## 一、夹具文件清单与对应测试

| 夹具文件 | Go 回归测试文件 | 覆盖范围 | 顶层核心字段 |
|---|---|---|---|
| `uri-parse-serialize.json` | `internal/core/golden_uri_test.go` | 全支持协议（18 种规范协议 + 6 种别名）的 URI 解析、`NodeIR` 标准化、重新序列化、`ClashProxy` 转换、非 URI 文本提取与 SS2022 校验 | `cases[]`, `nonUriExtractions[]`, `ss2022Validation[]` |
| `operators.json` | `internal/core/golden_operators_test.go` | 现代算子流水线（filter/rename/dedup/sort/script）、旧版 `---`/`keep:`/`proto:` 过滤、旧版 6 阶段转换管道、受限表达式 DSL | `operatorChainCases[]`, `legacyFilterCases[]`, `legacyTransformCases[]`, `dslExpressionCases[]` |
| `client-outputs.json` | `internal/subscription/golden_clients_test.go` | 全目标客户端格式（Clash/Mihomo、Stash、Proxies-Only、Multi-Socks+Relay、Sing-box 1.12/1.14、Shadowrocket `.conf` & 节点列表、Base64、纯文本、Surge v4、Loon、QuanX、Egern） | `sampleNodes[]`, `cases[]` |

---

## 二、JSON Schema 约定

所有夹具文件遵循统一的确定性信封结构（**禁止包含时间戳或随机 UUID**）：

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

1. **`uri-parse-serialize.json`**：
   - `cases[]`：`{ id, description, protocol, input, expected: { parsedIR, serializedUrl, clashProxy } }`（非法输入三者均为 `null`）。
   - `nonUriExtractions[]`：`{ id, description, format, input, expectedUrls }`。
   - `ss2022Validation[]`：`{ id, description, input, expectedValidate, expectedFix }`。
2. **`operators.json`**：
   - `operatorChainCases[]`：`{ id, description, inputNodes, operators, context, expectedNodes }`。
   - `legacyFilterCases[]`：`{ id, description, inputNodes, excludeText, expectedNodes }`。
   - `legacyTransformCases[]`：`{ id, description, inputNodes, transformConfig, context, expectedNodes }`。
   - `dslExpressionCases[]`：`{ id, kind: "expression" | "template", input, context, expected }`。
3. **`client-outputs.json`**：
   - `cases[]`：`{ id, description, targetFormat, generatorApi, inputNodes, options, expectedOutput }`。

---

## 三、运行黄金回归测试

在仓库根目录执行：

```bash
# 运行核心协议解析、算子链与多客户端输出黄金回归测试（零 CGO）
CGO_ENABLED=0 go test -count=1 ./internal/core ./internal/subscription

# 带并发竞争检测运行
CGO_ENABLED=1 go test -race -count=1 ./internal/core ./internal/subscription
```

---

## 四、维护与比对不变量

1. **禁止静默放宽断言**：修改协议解析、算子链或订阅输出时，若刻意变更行为，必须先评审兼容性再同步更新对应夹具用例。
2. **YAML / JSON 文本与结构双重不变量**：
   - **Plain / Base64 / Surge / Loon / QuanX / Shadowrocket 文本**：做逐行等价或规范化空行断言。
   - **Sing-box JSON**：反序列化为 JSON AST 进行结构等价断言，避免 `map` 键顺序差异导致误报。
   - **Clash / Egern YAML**：使用 `yaml.v3` 解析后做结构等价断言，同时校验序列化不变量（如 `2` 空格缩进、不折行、XHTTP `download-settings` 中显式空字符串 `servername: ""` 与 `public-key: ""` 不被 `omitempty` 吞掉）。
3. **正则语义兼容**：涉及负向先行断言（如 `(?!...)`）或反向引用的算子用例使用 `github.com/dlclark/regexp2`（带匹配超时）验证，确保与前端/规则引擎行为一致。
