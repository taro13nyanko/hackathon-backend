package usecase

import "time"

// AI の呼び出し回数を DB で数える（サーバーの台数・インスタンスの入れ替わりに関係なく効く）。
//
// 模型づくり（POST /figures）は最上位のモデルを使い、1回に 20〜30 秒かかる。
// メモリの Limiter（1分あたり）だと、順番に叩くだけで1分の窓に収まらず、インスタンスが増えると上限も増えるので、
// 「短い時間の上限」と「1日の上限」を DB に記録した呼び出しで数える。

// CallWindow は「Window の間に Max 回まで」。
type CallWindow struct {
	Max    int
	Window time.Duration
}

// CallQuota は AI の呼び出し回数の記録係（本物は dao.AICallDao）。
type CallQuota interface {
	// Take は、userId の kind の呼び出しが windows のどれも超えないなら1回と記録して true を返す。
	// どれかを超えるなら記録せずに false を返す。同じ人の同時の要求は1つずつ数える。
	Take(userId, kind string, now time.Time, windows []CallWindow) (bool, error)
}

// 模型づくりの上限。1体＝下書き＋仕上げの2回なので、10分で5体・1日20体まで（管理者は数えない）。
const (
	FigureKind        = "figure"
	FigureShortMax    = 10
	FigureShortWindow = 10 * time.Minute
	FigureDayMax      = 40
)

// FigureWindows は模型づくりの上限（短い時間と1日）。
var FigureWindows = []CallWindow{
	{Max: FigureShortMax, Window: FigureShortWindow},
	{Max: FigureDayMax, Window: 24 * time.Hour},
}
