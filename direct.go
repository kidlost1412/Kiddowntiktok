package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

var hydration = regexp.MustCompile("(?is)<script[^>]*\\bid\\s*=\\s*[\"']__UNIVERSAL_DATA_FOR_REHYDRATION__[\"'][^>]*>(.*?)</script\\s*>")
var sigi = regexp.MustCompile("(?is)<script[^>]*\\bid\\s*=\\s*[\"'](?:SIGI_STATE|sigi-persisted-data)[\"'][^>]*>(.*?)</script\\s*>")
var resolutionTag = regexp.MustCompile("(?i)(?:^|[^0-9])([0-9]{3,4})p(?:[^a-z0-9]|$)")

const browserUA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

type variant struct {
	Raw, Label string
	Size       int64
	ShortEdge  int
	Bitrate    int
}

type webAddress struct {
	URLList  []string
	DataSize int64
	Width    int
	Height   int
	URLKey   string
}

func address(raw json.RawMessage) webAddress {
	var single string
	if json.Unmarshal(raw, &single) == nil {
		if single == "" {
			return webAddress{}
		}
		return webAddress{URLList: []string{single}}
	}
	var result webAddress
	_ = json.Unmarshal(raw, &result)
	return result
}

type webPost struct {
	ID         string
	CreateTime json.RawMessage
	Author     struct{ UniqueID string }
	Video      struct {
		PlayAddr     json.RawMessage
		DownloadAddr json.RawMessage
		Width        int
		Height       int
		BitrateInfo  []struct {
			PlayAddr  json.RawMessage
			Bitrate   int
			CodecType string
			GearName  string
		}
	}
}

func readWebPost(raw []byte, id string) webPost {
	var document struct {
		Scope struct {
			Detail struct {
				Info struct {
					Item webPost `json:"itemStruct"`
				} `json:"itemInfo"`
			} `json:"webapp.video-detail"`
		} `json:"__DEFAULT_SCOPE__"`
	}
	if match := hydration.FindSubmatch(raw); len(match) > 1 {
		_ = json.Unmarshal(match[1], &document)
		if item := document.Scope.Detail.Info.Item; item.ID == id {
			return item
		}
	}
	if match := sigi.FindSubmatch(raw); len(match) > 1 {
		var state struct{ ItemModule map[string]webPost }
		_ = json.Unmarshal(match[1], &state)
		item := state.ItemModule[id]
		if item.ID == id {
			return item
		}
	}
	return webPost{}
}
func directVariants(item webPost) []variant {
	seen := map[string]bool{}
	result := []variant{}
	add := func(addr webAddress, label string, edge, bitrate int) {
		for _, raw := range addr.URLList {
			if raw == "" || seen[raw] {
				continue
			}
			seen[raw] = true
			result = append(result, variant{raw, label, addr.DataSize, edge, bitrate})
		}
	}
	for _, info := range item.Video.BitrateInfo {
		addr := address(info.PlayAddr)
		codec := strings.ToLower(info.CodecType + " " + addr.URLKey)
		if strings.Contains(codec, "bytevc2") || strings.Contains(codec, "h266") {
			continue
		}
		edge := min(addr.Width, addr.Height)
		if edge == 0 {
			if m := resolutionTag.FindStringSubmatch(addr.URLKey + " " + info.GearName); len(m) > 1 {
				edge, _ = strconv.Atoi(m[1])
			}
		}
		add(addr, "source", edge, info.Bitrate)
	}
	add(address(item.Video.PlayAddr), "source", 0, 0)
	add(address(item.Video.DownloadAddr), "source", 0, 0)
	sort.SliceStable(result, func(i, j int) bool {
		if result[i].ShortEdge != result[j].ShortEdge {
			return result[i].ShortEdge > result[j].ShortEdge
		}
		return result[i].Bitrate > result[j].Bitrate
	})
	return result
}

func directMedia(ctx context.Context, client *http.Client, link, id string) (mediaData, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return mediaData{}, err
	}
	req.Header.Set("User-Agent", browserUA)
	req.Header.Set("Accept", "text/html")
	res, err := client.Do(req)
	if err != nil {
		return mediaData{}, err
	}
	defer res.Body.Close()
	if res.StatusCode == 429 {
		return mediaData{}, httpFailure(res)
	}
	if res.StatusCode != 200 {
		return mediaData{}, errNoMP4
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, 6<<20))
	if err != nil {
		return mediaData{}, err
	}
	item := readWebPost(raw, id)
	choices := directVariants(item)
	if len(choices) == 0 {
		return mediaData{}, errNoMP4
	}
	created, _ := strconv.ParseInt(strings.Trim(string(item.CreateTime), "\""), 10, 64)
	out := mediaData{ID: item.ID, Created: created, Variants: choices}
	out.Author.Username = item.Author.UniqueID
	return out, nil
}
