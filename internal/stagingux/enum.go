package stagingux

// DescribeEnum describes standard argument choices in the interface language.
func DescribeEnum(value, language string) string {
	row := enumDescriptions[value]
	switch language {
	case "zh-Hans":
		return row[1]
	case "ja":
		return row[2]
	default:
		return row[0]
	}
}

var enumDescriptions = map[string][3]string{
	"bottom":    {"Bottom", "下方", "下"},
	"top":       {"Top", "上方", "上"},
	"instant":   {"Apply immediately", "立即切换", "即時に切り替え"},
	"scale":     {"Change size", "缩放", "拡大・縮小"},
	"slide":     {"Slide", "滑动", "スライド"},
	"jump":      {"Jump", "跳跃", "ジャンプ"},
	"linear":    {"Constant speed", "匀速", "等速"},
	"easeIn":    {"Accelerate", "先慢后快", "加速"},
	"easeOut":   {"Decelerate", "先快后慢", "減速"},
	"easeInOut": {"Accelerate then decelerate", "先加速后减速", "加速後に減速"},

	"all":     {"All portrait slots", "全部立绘槽位", "立ち絵の全スロット"},
	"black":   {"Black", "黑色", "黒"},
	"center":  {"Center", "居中", "中央"},
	"current": {"Current speaker", "当前说话人", "現在の話者"},
	"dim":     {"Dim the scene", "压暗画面", "画面を暗くする"},
	"down":    {"Downward", "向下", "下へ"},
	"fade":    {"Crossfade", "交叉淡换", "クロスフェード"},
	"false":   {"Off", "关闭", "オフ"},
	"flinch":  {"Recoil", "向后缩退", "のけぞる"},
	"hop":     {"Hop upward", "轻跳", "軽く跳ねる"},
	"left":    {"Left", "左", "左"},
	"night":   {"Cool night tint", "冷色夜景", "夜の寒色"},
	"nod":     {"Nod once", "轻点头", "うなずく"},
	"none":    {"None", "无", "なし"},
	"red":     {"Red", "红色", "赤"},
	"right":   {"Right", "右", "右"},
	"sepia":   {"Sepia tint", "怀旧棕色", "セピア色"},
	"shiver":  {"Quiver left and right", "左右微颤", "左右に震える"},
	"sunset":  {"Warm sunset tint", "暖色夕照", "夕日の暖色"},
	"true":    {"On", "开启", "オン"},
	"up":      {"Upward", "向上", "上へ"},
	"white":   {"White", "白色", "白"},
	"wipe":    {"Directional wipe", "定向擦除", "方向指定ワイプ"},
}
