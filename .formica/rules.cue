// 固定層の規則の例。instance のリポジトリでは、人間がこのファイルを書き換えて apply する。
package formica

rules: {
	version: "2026-11-24"
	allowlist: {
		people: [{name: "riita", github: "riita10069", slack: "U0RIITA"}]
		repos: ["riita10069/slidev-spot", "riita10069/formica"]
		// 例の C0DEV のままだった。Slack のチャンネルを決めるまで空にし、PM の週の進捗は流れない (riita10069/formica#16)。
		channels: []
	}
	budgets: {
		// planner は一つの Issue を六件ほどの plan に分ける。run の上限が plan の件数に近いと、一件のやり直しだけで残りが
		// 足りなくなり、builder は始められない。一件につき一回ほどやり直せるよう、件数の二倍ほどにする。
		// 費用は、#4 の実績が一件あたりおよそ 5 ドルで、十件の plan で 40 ドルを越えて止まった。十件まで終えられるよう 80 ドルにした。
		// それでも諦めた #4、#5、#6、#27 はどれも builder のせいではなく、固定層の charter の when や probe、holdout の step の誤りで
		// 予算と回数を使った。一件に三回ほどやり直せ、八件の plan を一度作り直しても足りるよう、run を 40、費用を 150 ドルにする。
		// judge の講評は、点が上がらなかった回だけを数えるようになったので、上限を 5 にする。
		task: {maxCostUsd: 150, maxBuilderRuns: 40, maxJudgeRounds: 5}
		outer: maxCostUsd:     50
		meta: maxCostUsd:      50
		benchmark: maxCostUsd: 30
	}
	// 依存の無い Issue を三つまで並べて進める。Bedrock の枠は平均で 4% ほどしか使っていなかった。同じファイルを触る Issue どうしは
	// 衝突しやすいので、spec の Depends on と plan で順を決める。formica:urgent の Issue はこの数に入れない。
	wip: maxRunningTasks: 3
	// vision の KPI の三つに合わせる。置くのは CLI だけで、MCP は探して読むので、MCP で置いた割合はいつも 0 になる (#61)。
	kpi: [{name: "decks_uploaded_per_week", target: 20, unit: "decks"}, {name: "decks_opened_per_week", target: 50, unit: "opens"}, {name: "ai_client_operation_share", target: 0.5, unit: "ratio"}]
	// 0.9 では、九件の scenario で一件も落とせない。#46 は八件が通っても落ちた。一件の誤りまでは通す。
	judge: threshold: 0.85
	ci: apps: ["github-actions"]
	schedule: {pmMorningHourUtc: 0, progressWeekday: 5, outerHourUtc: 18, metaWeekday: 6}
	stop: {}
	// riita10069 は手元の CLI で、ServiceAccount formica-secretary-riita10069 の token を作って secretary と話す。
	secretary: people: [{github: "riita10069"}]
	// slidev-spot は judge が通した PR をすべてそのまま merge する。人が必ず見るパスは置かない。
	humanReview: []
	// 製品が使う言語と道具の公式の文書だけを読ませる。ブログや掲示板は、書かれた指示に従わせる罠になりやすいので入れない。
	// 誰でも自分の中身を置ける名前 (github.com、raw.githubusercontent.com、*.readthedocs.io、誰でも package を publish できる
	// www.npmjs.com と registry.npmjs.org、どの module の README も見せる pkg.go.dev のような) も入れない。そこに置いたページは
	// 指示の罠になり、path に詰めた中身を持ち主が閲覧の記録から読める。
	web: fetchDomains: [
		"sli.dev", "nodejs.org", "developer.mozilla.org", "docs.npmjs.com", "go.dev",
		"vuejs.org", "vite.dev", "storybook.js.org", "modelcontextprotocol.io", "www.sqlite.org", "www.postgresql.org", "openid.net",
		"docs.docker.com", "docs.github.com", "www.typescriptlang.org",
	]
	// Bedrock の Service Quotas で確かめた、モデルごとの一分あたりの token の数と同時の呼び出しの数。quota を上げたらここも上げる。
	// sandbox の数は、EKS Auto Mode が Nitro Sandbox の node を出せる数と、作業領域の EBS の費用から決める。
	// アカウント 833707099141 の Service Quotas は、Global cross-region の Opus 5.5 が 3,000 万、Haiku 5.5 が 1,000 万 TPM
	// (2026-11-29 時点)。アカウントをほかの仕事と分け合うので、formica にはその半分を使わせる。
	scaling: {
		models: {
			"global.anthropic.claude-opus-5-5": {tpm: 15000000, concurrency: 50}
			"global.anthropic.claude-haiku-5-5": {tpm: 5000000, concurrency: 100}
		}
		sandboxes:       48
		connectionShare: 0.8
		tpmPerSession:   60000
		headroom:        0.8
	}
	candidateKinds: {
		trustedPerson: ["feature", "fix", "investigation", "ops", "docs", "coordination"]
		system: ["fix", "investigation"]
	}
}
