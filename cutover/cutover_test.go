package cutover

import "testing"

func TestProcessUsesShortTTLAndKeepsRollbackTarget(t *testing.T) {
	cases := []struct {
		name      string
		content   string
		processed bool
	}{
		{name: "subscriber asset", content: "chapter-7", processed: true},
		{name: "empty asset", content: " ", processed: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Process(Asset{Slug: "launch", Content: tc.content, Subscriber: "member-17"}, "creator.example", "old.edge.example")
			if got.TTL != 60 || got.RollbackDNS != "old.edge.example" || got.Processed != tc.processed {
				t.Fatalf("delivery = %#v", got)
			}
		})
	}
}
