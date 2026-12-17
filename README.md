# insight-mock

Insight 数字孪生平台**规范驱动的模拟数据生成器**（纯 Go 标准库，零外部依赖）：读取任意数据规范（spec.json），按字段类型与枚举生成规范 JSONL 事件流，供 [insight-studio](https://github.com/insight-space/insight-studio) 日志回放与 [insight-viewer](https://github.com/insight-space/insight-viewer) 大屏演示消费。

不绑定特定业务：换一份 spec.json 即可生成另一个领域的数据。

## 快速开始

```bash
go run .    # 使用默认规范（../insight-data/dataspecs/logistics-query/spec.json）
```

参数：

| 参数 | 默认 | 说明 |
|---|---|---|
| `-spec` | `../insight-data/dataspecs/logistics-query/spec.json` | 数据规范路径 |
| `-date` | 今天 | 数据日期（本地时区） |
| `-events` | 7000 | 事件总数 |
| `-start` / `-end` | 8 / 20 | 营业时段（小时），time 字段按时段分布 |
| `-seed` | 20261216 | 随机种子（固定种子可复现） |
| `-out` | `data` | 输出目录 |

产物：`{out}/mock-{specId}-{date}.jsonl`（`out/` 目录已 gitignore）。

## 生成规则要点

- `time` 键 → 营业时段时间轴（工作时段均匀分布）
- `enum` 字段 → 按枚举均匀抽取（含 `SUCCESS` 值时 95% 命中）
- `cache`/布尔字段 → 35% 为 true
- `ms` 单位数值 → 分档（快/中/慢）；「元」单位数值 → 金额分档
- `customer` 键 → 客户编号 1..8

## spec.json 格式

见 [insight-data](https://github.com/insight-space/insight-data) 仓 `dataspecs/logistics-query/spec.json`：`fields[]` 定义 `key/label/type`（string / number / bool / enum）与 `values[]` 枚举。
