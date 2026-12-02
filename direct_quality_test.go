package main

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestPublicVideoVariants(t *testing.T) {
	id := "7678285236383272210"
	body := "{" + "\"id\":\"" + id + "\",\"video\":{\"playAddr\":\"https://v.tiktokcdn.com/default.mp4\",\"bitrateInfo\":[" +
		"{\"Bitrate\":740000,\"PlayAddr\":{\"UrlKey\":\"h264_540p_740000\",\"UrlList\":[\"https://v.tiktokcdn.com/540.mp4\"]}}," +
		"{\"Bitrate\":990000,\"PlayAddr\":{\"Width\":720,\"Height\":1280,\"UrlList\":[\"https://v.tiktokcdn.com/720-low.mp4\"]}}," +
		"{\"Bitrate\":1400000,\"PlayAddr\":{\"UrlKey\":\"h264_720p_1400000\",\"UrlList\":[\"https://v.tiktokcdn.com/720-high.mp4\"]}}," +
		"{\"CodecType\":\"bytevc2\",\"Bitrate\":2000000,\"PlayAddr\":{\"UrlKey\":\"bytevc2_1080p_2000000\",\"UrlList\":[\"https://v.tiktokcdn.com/unsupported.mp4\"]}}]}}"
	pages := []string{
		"<script id=\"__UNIVERSAL_DATA_FOR_REHYDRATION__\">{\"__DEFAULT_SCOPE__\":{\"webapp.video-detail\":{\"itemInfo\":{\"itemStruct\":" + body + "}}}}</script>",
		"<script id=\"SIGI_STATE\">{\"ItemModule\":{\"" + id + "\":" + body + "}}</script>",
	}
	for _, page := range pages {
		got := directVariants(readWebPost([]byte(page), id))
		if len(got) != 4 || !strings.Contains(got[0].Raw, "720-high") || !strings.Contains(got[1].Raw, "720-low") || !strings.Contains(got[2].Raw, "540.mp4") {
			t.Fatalf("Wrong order: %+v", got)
		}
		if len(directVariants(readWebPost([]byte(page), "1111111111111111111"))) != 0 {
			t.Fatal("Matched different video")
		}
	}
}

func TestProviderCooldownIsolation(t *testing.T) {
	direct, fallback := newGate(5), newGate(5)
	ctx := t.Context()
	_, _ = runProvider(ctx, fallback, func() (string, error) {
		return "", &transferError{"limited", true, time.Minute}
	})
	short, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
	defer cancel()
	if err := fallback.take(short); err == nil {
		t.Fatal("Fallback ignored cooldown")
	}
	if err := direct.take(ctx); err != nil {
		t.Fatal(err)
	}
	if direct.limit != 5 || fallback.limit != 1 {
		t.Fatal("Rate limit affected unrelated provider")
	}
	direct.release()
}
