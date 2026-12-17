// Insight Mock：规范驱动的模拟数据生成器——读取任意数据规范（insight-data/dataspecs/{id}/spec.json，
// 格式见 docs/数据绑定规范.md），按字段类型/枚举生成符合该规范的 JSONL 事件流。
// 不绑定特定业务（logistics-query 只是默认示例规范）；studio 日志回放与 web 大屏拖拽即用。
//
// 字段生成策略（按字段特征的自适应启发，非特定业务语义）：
//   time 键            → 事件时间戳（营业时段到达曲线，按 -start/-end）
//   enum 含 SUCCESS    → SUCCESS 95%，其余均分（状态类字段拟真）
//   bool 键含 cache    → 35% true（缓存类字段拟真），其余 30%
//   number 单位 ms     → 20..5000 整数；单位含元/¥ → 0.01..15 两位小数；其余 0..100
//   键含 customer      → 1..8（客户/设备编号类）
//   其余 string        → MOCK-XXXX 记号
//
// 用法：go run . [-spec ../insight-data/dataspecs/logistics-query/spec.json] [-date 今天] [-events 7000]
//       [-start 8] [-end 20] [-seed 20261216] [-out data]
// 产物：{out}/mock-{specId}-{date}.jsonl（固定种子可复现）
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ---- 规范结构（与 studio internal/dataspec 的 Spec 契约一致，本工具独立定义避免跨模块依赖） ----

type EnumValue struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

type Field struct {
	Key    string      `json:"key"`
	Label  string      `json:"label"`
	Type   string      `json:"type"`
	Unit   string      `json:"unit,omitempty"`
	Values []EnumValue `json:"values,omitempty"`
}

type Spec struct {
	Version string  `json:"version"`
	ID      string  `json:"id"`
	Name    string  `json:"name"`
	Fields  []Field `json:"fields"`
}

// hourWeight 到达量权重（0..23，营业时段午后峰值）
var hourWeight = [24]int{0, 0, 0, 0, 0, 0, 0, 0, 4, 8, 12, 15, 17, 16, 14, 12, 10, 8, 6, 4, 2, 0, 0, 0}

func main() {
	var (
		spec   = flag.String("spec", "../insight-data/dataspecs/logistics-query/spec.json", "数据规范 spec.json 路径")
		date   = flag.String("date", time.Now().Format("2006-01-02"), "数据日期（本地时区）")
		events = flag.Int("events", 7000, "事件总数")
		startH = flag.Int("start", 8, "营业开始小时")
		endH   = flag.Int("end", 20, "营业结束小时")
		seed   = flag.Int64("seed", 20261216, "随机种子（默认可复现）")
		out    = flag.String("out", "data", "输出目录（相对当前目录）")
	)
	flag.Parse()

	sp, err := loadSpec(*spec)
	if err != nil {
		fmt.Fprintf(os.Stderr, "读取规范失败: %v\n", err)
		os.Exit(1)
	}
	day, err := time.ParseInLocation("2006-01-02", *date, time.Local)
	if err != nil {
		fmt.Fprintf(os.Stderr, "非法日期 %q: %v\n", *date, err)
		os.Exit(1)
	}
	if *startH < 0 || *endH > 24 || *startH >= *endH {
		fmt.Fprintf(os.Stderr, "非法时段 %d..%d\n", *startH, *endH)
		os.Exit(1)
	}

	rnd := rand.New(rand.NewSource(*seed))
	gen := newGenerator(sp, rnd)

	totalW := 0
	for h := *startH; h < *endH; h++ {
		totalW += hourWeight[h]
	}

	if err := os.MkdirAll(*out, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "建目录失败: %v\n", err)
		os.Exit(1)
	}
	path := filepath.Join(*out, fmt.Sprintf("mock-%s-%s.jsonl", sp.ID, *date))
	f, err := os.Create(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "创建文件失败: %v\n", err)
		os.Exit(1)
	}
	defer f.Close()
	enc := json.NewEncoder(f)

	n := 0
	for h := *startH; h < *endH && n < *events; h++ {
		hCount := *events * hourWeight[h] / totalW
		if h == *endH-1 {
			hCount = *events - n // 末小时吃剩余，保证总数
		}
		t := float64(day.Unix() + int64(h)*3600)
		for i := 0; i < hCount && n < *events; i++ {
			t += 3600.0/float64(hCount) * (0.4 + rnd.Float64()*1.2)
			ev := gen.event(t)
			if err := enc.Encode(ev); err != nil {
				fmt.Fprintf(os.Stderr, "写入失败: %v\n", err)
				os.Exit(1)
			}
			gen.observe(ev)
			n++
		}
	}

	fmt.Printf("mock 数据已生成: %s（规范 %s · %s，%d 字段）\n", path, sp.ID, sp.Name, len(sp.Fields))
	fmt.Printf("事件 %d\n", n)
	gen.report()
}

func loadSpec(path string) (*Spec, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var sp Spec
	if err := json.Unmarshal(b, &sp); err != nil {
		return nil, fmt.Errorf("解析 %s: %w", path, err)
	}
	if sp.ID == "" || len(sp.Fields) == 0 {
		return nil, fmt.Errorf("规范 %s 缺少 id 或 fields", path)
	}
	hasTime := false
	for _, f := range sp.Fields {
		switch f.Type {
		case "number", "string", "bool", "enum":
		default:
			return nil, fmt.Errorf("字段 %s 类型非法: %s", f.Key, f.Type)
		}
		if strings.EqualFold(f.Key, "time") {
			hasTime = true
		}
	}
	if !hasTime {
		return nil, fmt.Errorf("规范 %s 缺少 time 字段（回放需要时间轴）", sp.ID)
	}
	return &sp, nil
}

// generator 按字段特征生成值并统计
type generator struct {
	spec *Spec
	rnd  *rand.Rand
	stat map[string]map[string]int // 字段 → 值 → 次数
}

func newGenerator(sp *Spec, rnd *rand.Rand) *generator {
	g := &generator{spec: sp, rnd: rnd, stat: map[string]map[string]int{}}
	for _, f := range sp.Fields {
		if f.Type == "enum" || f.Type == "bool" {
			g.stat[f.Key] = map[string]int{}
		}
	}
	return g
}

func (g *generator) event(t float64) map[string]any {
	ev := map[string]any{}
	for _, f := range g.spec.Fields {
		ev[f.Key] = g.value(f, t)
	}
	return ev
}

func (g *generator) value(f Field, t float64) any {
	key := strings.ToLower(f.Key)
	switch {
	case strings.EqualFold(f.Key, "time"):
		return int64(t)
	case f.Type == "enum":
		return g.pickEnum(f)
	case f.Type == "bool":
		v := g.rnd.Float64() < g.boolRate(key)
		return v
	case f.Type == "number":
		return g.number(f, key)
	default:
		return fmt.Sprintf("MOCK-%04d", g.rnd.Intn(10000))
	}
}

func (g *generator) pickEnum(f Field) string {
	// 状态类字段：SUCCESS 95%、其余均分
	values := make([]string, 0, len(f.Values))
	for _, v := range f.Values {
		values = append(values, v.Value)
	}
	hasSuccess := false
	for _, v := range values {
		if v == "SUCCESS" {
			hasSuccess = true
			break
		}
	}
	if hasSuccess && g.rnd.Float64() < 0.95 {
		return "SUCCESS"
	}
	return values[g.rnd.Intn(len(values))]
}

func (g *generator) boolRate(key string) float64 {
	if strings.Contains(key, "cache") {
		return 0.35
	}
	return 0.3
}

func (g *generator) number(f Field, key string) any {
	unit := strings.ToLower(f.Unit)
	if strings.Contains(unit, "ms") {
		return 20 + g.rnd.Intn(4980)
	}
	if strings.Contains(unit, "元") || strings.Contains(unit, "¥") || strings.Contains(unit, "yuan") {
		return float64(g.rnd.Intn(1500)) / 100
	}
	if strings.Contains(key, "customer") || strings.Contains(key, "device") {
		return 1 + g.rnd.Intn(8)
	}
	return g.rnd.Intn(101)
}

func (g *generator) observe(ev map[string]any) {
	for k, m := range g.stat {
		switch v := ev[k].(type) {
		case bool:
			if v {
				m["true"]++
			} else {
				m["false"]++
			}
		case string:
			m[v]++
		}
	}
}

func (g *generator) report() {
	for _, f := range g.spec.Fields {
		m := g.stat[f.Key]
		if m == nil {
			continue
		}
		fmt.Printf("  %-14s", f.Key)
		if f.Type == "enum" {
			for _, v := range f.Values {
				fmt.Printf(" %s=%d", v.Value, m[v.Value])
			}
		} else {
			fmt.Printf(" true=%d false=%d", m["true"], m["false"])
		}
		fmt.Println()
	}
}
