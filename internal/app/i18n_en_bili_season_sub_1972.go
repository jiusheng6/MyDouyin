package app

var enTextBiliSeasonSub1972 = map[string]string{
	"订阅合集":       "Subscribe",
	"已取消订阅合集":    "Unsubscribed from the collection",
	"点击取消订阅这个合集": "Click to unsubscribe from this collection",
	"已订阅合集，可在「我的 → 合集与订阅」里查看":  "Subscribed. Find it in Mine → Collections & Subscriptions",
	"订阅后可在「我的 → 合集与订阅」里找到这个合集": "Subscribe to find this collection in Mine → Collections & Subscriptions",
}

func init() { enText = mergeEnText(enText, enTextBiliSeasonSub1972) }
