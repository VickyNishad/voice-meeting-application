package livekit

import "testing"

func TestServerWSURLIsDerivedFromAPIURL(t *testing.T) {
	for api, want := range map[string]string{
		"http://livekit:7880":     "ws://livekit:7880",
		"https://lk.example.test": "wss://lk.example.test",
		"http://localhost:57880/": "ws://localhost:57880/",
	} {
		c := New(api, "ws://public.example.test", "k", "s")
		if got := c.ServerWSURL(); got != want {
			t.Errorf("%s: got %s want %s", api, got, want)
		}
		if c.WSURL() != "ws://public.example.test" {
			t.Errorf("client URL changed: %s", c.WSURL())
		}
	}
}
