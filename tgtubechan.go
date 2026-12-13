/*
F("%d", 
DEBUG { @Suspend
*/
/*
https://github.com/shoce/tgtubechan/actions/
https://github.com/kkdai/youtube/v2/
https://developers.google.com/youtube/v3/docs/playlistItems/list
https://console.cloud.google.com/apis/api/youtube.googleapis.com/quotas
https://core.telegram.org/bots/api
https://github.com/shoce/tgtubechan/actions
*/
/*
go get github.com/kkdai/youtube/v2@master
GoGet
GoFmt
GoBuildNull
*/
// TODO cache playlists

package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
	"image"
	_ "image/jpeg"
	"image/png"
	"golang.org/x/exp/slices"
	_ "golang.org/x/image/webp"
	yaml "github.com/goccy/go-yaml"
	ytdl "github.com/kkdai/youtube/v2"
	youtubeoption "google.golang.org/api/option"
	youtube "google.golang.org/api/youtube/v3"
	tg "github.com/shoce/tg"
	yssclient "github.com/shoce/yss/client"
)

const (
	SP = " "
	NL = "\n"
	BEAT = time.Duration(24) * time.Hour / 1000
	TgUpdateLogMaxSizeDefault = 12
	IntervalDefault = "1m11s"
	YtCheckIntervalDefault = "1h11m11s"
	MsgEmbeddingDisabled = "embedding of this video has been disabled"
	MsgLoginRequired = "login required to confirm your age"
)

var (
	Config TgTubeChanConfig
	Ctx context.Context
	HttpClient = &http.Client{}
	YssClient yssclient.YssClient
	YtdlCl ytdl.Client
	YtSvc *youtube.Service
	ENUFF = errors.New("ENUFF")
	TgBotUserId int64
	TgTitleCleanRe *regexp.Regexp
	YtChannelReText = `youtube\.com/@([-_A-Za-z0-9]+)`
	YtChannelRe *regexp.Regexp
	BTOI = map[bool]int{false: 0, true: 1}
	FI = strconv.FormatInt
	EF = fmt.Errorf
	F = fmt.Sprintf
	pout = fmt.Print
	exit = os.Exit
)

type TgTubeChanChannel struct {
	YtUsername string `yaml:"YtUsername"`
	YtChannelId string `yaml:"YtChannelId"`
	YtPlaylistId string `yaml:"YtPlaylistId"`
	YtLast string `yaml:"YtLast"`

	TgChatId string `yaml:"TgChatId"`
	TgPerformer string `yaml:"TgPerformer"`
	TgTitleCleanRe string `yaml:"TgTitleCleanRe"`
	TgTitleUnquote bool `yaml:"TgTitleUnquote"`
	TgSkipPhoto bool `yaml:"TgSkipPhoto"`
	TgSkipDescription bool `yaml:"TgSkipDescription"`

	Suspend bool `yaml:"Suspend"`
}

type TgTubeChanConfig struct {
	DEBUG bool `yaml:"DEBUG"`
	Interval time.Duration `yaml:"Interval"`
	Channels []TgTubeChanChannel `yaml:"Channels"`

	TgApiUrl string `yaml:"TgApiUrl"` // "https://api.telegram.org" "http://tgbotserver:80"
	TgToken  string `yaml:"TgToken"`
	TgChatId string `yaml:"TgChatId"`
	TgBossId string `yaml:"TgBossId"`
	TgUpdateLog []int64 `yaml:"TgUpdateLog,flow"`
	TgUpdateLogMaxSize int `yaml:"TgUpdateLogMaxSize"` // 12
	TgPlaylistVideosInterval time.Duration `yaml:"TgPlaylistVideosInterval"`
	TgAudioBitrateKbps int64 `yaml:"TgAudioBitrateKbps"` // 60

	DssUrl string `yaml:"DssUrl"` // "http://dss:80"
	YtKey string `yaml:"YtKey"`
	YtMaxResults int64  `yaml:"YtMaxResults"` // 50
	YtThrottle int64  `yaml:"YtThrottle"` // 12
	YtCheckInterval time.Duration `yaml:"YtCheckInterval"` // YtCheckIntervalDefault 1h11m11s
	YtCheckLast time.Time `yaml:"YtCheckLast"`
	YtUserAgent string `yaml:"YtUserAgent"` // "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.6 Safari/605.1.15"
	FfmpegPath string `yaml:"FfmpegPath"` // "/bin/ffmpeg"
	FfmpegGlobalOptions []string `yaml:"FfmpegGlobalOptions"` // []string{"-v", "panic"}
}

func ConfigGet() (err error) {
	err = Config.Get()
	if err!=nil { return err }
	if Config.DEBUG {
		tg.DEBUG = true
		YssClient.DEBUG = true
	}
	perr(F("INFO DEBUG <%t>", Config.DEBUG))
	if Config.Interval==0 {
		Config.Interval, err = time.ParseDuration(IntervalDefault)
		if err!=nil { return EF("time.ParseDuration IntervalDefault [%s] %v", IntervalDefault, err) }
	}
	perr(F("INFO Interval <%s>", Config.Interval))
	perr(F("INFO TgApiUrl [%s]", Config.TgApiUrl))
	if Config.TgApiUrl=="" { return EF("TgApiUrl empty") }
	tg.ApiUrl = Config.TgApiUrl
	if Config.TgToken=="" { return EF("TgToken empty") }
	if tgtokenparts := strings.Split(Config.TgToken, ":"); len(tgtokenparts) == 2 {
		TgBotUserId, err = strconv.ParseInt(tgtokenparts[0], 10, 64)
		if err!=nil { return EF("invalid bot user id [%s]", tgtokenparts[0]) }
	} else {
		return EF("TgToken format must be [TgBotUserId:TgBotPassword]")
	}
	tg.ApiToken = Config.TgToken
	if Config.TgChatId=="" { return EF("TgChatId empty") } 
	if Config.TgBossId=="" { return EF("TgBossId empty") } 
	perr(F("INFO TgUpdateLog %v", Config.TgUpdateLog))
	if Config.TgUpdateLogMaxSize <= 0 {
		Config.TgUpdateLogMaxSize = TgUpdateLogMaxSizeDefault
	}
	perr(F("INFO TgUpdateLogMaxSize <%d>", Config.TgUpdateLogMaxSize))
	if Config.TgPlaylistVideosInterval==0 { Config.TgPlaylistVideosInterval = 7 * time.Second } 
	if Config.TgAudioBitrateKbps==0 { return EF("TgAudioBitrateKbps empty") } 
	perr(F("INFO DssUrl [%s]", Config.DssUrl)) 
	for i, channel := range Config.Channels {
		if channel.YtUsername=="" { return EF("Channel <%d> YtUsername empty", i) }
		if channel.TgTitleCleanRe!="" {
			if _, err := regexp.Compile(channel.TgTitleCleanRe); err!=nil {
				return EF("Channel [%s] TgTitleCleanRe [%s] %v", channel.YtUsername, channel.TgTitleCleanRe, err)
			}
		}
	} 
	if Config.YtKey=="" { return EF("YtKey empty") } 
	if YtSvc, err = youtube.NewService(Ctx, youtubeoption.WithAPIKey(Config.YtKey)); err!=nil { return EF("youtube NewService %v", err) } 
	if Config.YtMaxResults==0 { Config.YtMaxResults = 50 } 
	if Config.YtThrottle==0 { Config.YtThrottle = 12 }
	perr(F("INFO YtThrottle <%d>", Config.YtThrottle)) 
	if Config.YtCheckInterval==0 {
		Config.YtCheckInterval, err = time.ParseDuration(YtCheckIntervalDefault)
		if err!=nil { return EF("time.ParseDuration YtCheckIntervalDefault [%s] %v", YtCheckIntervalDefault, err) }
	}
	perr(F("INFO YtCheckInterval <%s>", Config.YtCheckInterval))
	perr(F("INFO YtCheckLast <%s>", Config.YtCheckLast))
	perr(F("DEBUG FfmpegPath [%s]", Config.FfmpegPath))
	perr(F("DEBUG FfmpegGlobalOptions %s", AtonListStrings(Config.FfmpegGlobalOptions)))
	perr("DEBUG Channels")
	for _, channel := range Config.Channels {
		perr(F("DEBUG Suspend<%d> YtUsername[%s] YtLast<%s>", BTOI[channel.Suspend], channel.YtUsername, channel.YtLast))
	}
	perr("DEBUG")
	return nil
}

func TgGetUpdates() (err error) {

	var updatesoffset int64
	if len(Config.TgUpdateLog) > 0 {
		updatesoffset = Config.TgUpdateLog[len(Config.TgUpdateLog)-1] + 1
	}

	var uu []tg.Update
	uu, _, err = tg.GetUpdates(updatesoffset)
	if err != nil {
		return EF("tg.GetUpdates %v", err)
	}

	for _, u := range uu {
		perr(F("Update %s", strings.ReplaceAll(tg.F("%+v", u), NL, "<NL>")))
		if slices.Contains(Config.TgUpdateLog, u.UpdateId) {
			perr(F("WARNING this telegram update id <%d> was already processed, skipping", u.UpdateId))
			continue
		}
		Config.TgUpdateLog = append(Config.TgUpdateLog, u.UpdateId)
		if len(Config.TgUpdateLog) > Config.TgUpdateLogMaxSize {
			Config.TgUpdateLog = Config.TgUpdateLog[len(Config.TgUpdateLog)-Config.TgUpdateLogMaxSize:]
		}
		if err := Config.Put(); err != nil {
			return EF("Config.Put %v", err)
		}

		if u.MyChatMember.Date != 0 {
			mcm := u.MyChatMember
			tglog(F("@MyChatMember %#v", mcm))
			if FI(mcm.From.Id, 10) != Config.TgBossId { continue }
			if mcm.Chat.Type != "channel" { continue }
			if mcm.NewChatMember.User.Id != TgBotUserId { continue }
			if mcm.NewChatMember.Status == "administrator" {

				chatfullinfo, err := tg.GetChat(mcm.Chat.Id)
				if err!=nil { return EF("tg.GetChat <%d> %v", mcm.Chat.Id, err) }
				perr(F("DEBUG chatfullinfo.Description [%s]", chatfullinfo.Description))

				// https://pkg.go.dev/regexp#Regexp.FindStringSubmatch
				ssm := YtChannelRe.FindStringSubmatch(chatfullinfo.Description)
				perr(F("DEBUG YtChannelRe.FindStringSubmatch chatfullinfo.Description %#v", ssm))

				if len(ssm) != 2 { continue }

				newchannel := TgTubeChanChannel{
					YtUsername: ssm[1],
					TgChatId: FI(mcm.Chat.Id, 10),
					//TgPerformer: mcm.Chat.Title,
					TgSkipPhoto: false,
					TgSkipDescription: false,
				}
				tglog(F("DEBUG new channel %#v", newchannel))

				addchannel := true
				for i := range Config.Channels {
					if Config.Channels[i].YtUsername == newchannel.YtUsername {
						Config.Channels[i].Suspend = false
						perr(F("channel @YtUsername [%s] @Suspend <%t>", Config.Channels[i].YtUsername, Config.Channels[i].Suspend))
						addchannel = false
					}
				}
				if addchannel {
					tgmsg := tg.Bold(strings.ToUpper(mcm.Chat.Title)) + NL + NL + tg.Esc(chatfullinfo.Description)
					if _, tgerr := tg.SendMessage(tg.SendMessageRequest{
						ChatId: FI(mcm.Chat.Id, 10),
						Text: tgmsg,
					}); tgerr!=nil {
						perr(F("tg.SendMessage %v", tgerr))
						return tgerr
					}
					Config.Channels = append(Config.Channels, newchannel)
				}
				err = Config.Put()
				if err!=nil { return EF("Config.Put %v", err) }
				if chatfullinfo.Photo.BigFileId=="" {
					tglog(F("gonna set photo for chat [%s]", mcm.Chat.Title))
				}

			} else if mcm.NewChatMember.Status == "left" {

				for i := range Config.Channels {
					if Config.Channels[i].TgChatId == FI(mcm.Chat.Id, 10) {
						Config.Channels[i].Suspend = true
						perr(F("channel @YtUsername [%s] @Suspend <%t>", Config.Channels[i].YtUsername, Config.Channels[i].Suspend))
						err = Config.Put()
						if err!=nil { return EF("Config.Put %v", err) }
					}
				}

			}

		}
	}

	return nil

}

func processYtChannel(channel *TgTubeChanChannel) (err error) {
	if channel.YtPlaylistId=="" {
		if channel.YtUsername=="" && channel.YtChannelId=="" { return EF("both YtUsername and YtChannelId empty") }
		// https://developers.google.com/youtube/v3/docs/channels/list
		channelslistcall := YtSvc.Channels.List([]string{"id", "snippet", "contentDetails"}).MaxResults(11)
		if channel.YtChannelId!="" {
			channelslistcall = channelslistcall.Id(channel.YtChannelId)
		} else if channel.YtUsername!="" {
			// https://developers.google.com/youtube/v3/docs/channels/list#forHandle
			channelslistcall = channelslistcall.ForHandle(channel.YtUsername)
		}
		channelslist, err := channelslistcall.Do()
		if err!=nil { return EF("channels/list %v", err) }
		if len(channelslist.Items)==0 { return EF("channels/list empty result") }
		for _, c := range channelslist.Items {
			tglog(F(
				"DEBUG %s channel id [%s] title [%s] uploads playlist id <%v>",
				channel.YtUsername, c.Id, c.Snippet.Title, c.ContentDetails.RelatedPlaylists.Uploads,
			))
		}
		if len(channelslist.Items) > 1 { return EF("channels/list more than one result") } 
		if channel.YtChannelId=="" { channel.YtChannelId = channelslist.Items[0].Id }
		channel.YtPlaylistId = channelslist.Items[0].ContentDetails.RelatedPlaylists.Uploads
		err = Config.Put()
		if err!=nil { return EF("Config.Put %v", err) }
	}
	var videos []youtube.PlaylistItemSnippet
	// https://developers.google.com/youtube/v3/docs/playlistItems/list
	playlistitemslistcall := YtSvc.PlaylistItems.List([]string{"id", "snippet", "contentDetails"}).MaxResults(Config.YtMaxResults)
	playlistitemslistcall = playlistitemslistcall.PlaylistId(channel.YtPlaylistId)
	// TODO request results sorted by date asc
	if err = playlistitemslistcall.Pages(
		Ctx,
		func(resp *youtube.PlaylistItemListResponse) error {
			for _, item := range resp.Items {
				//log("DEBUG %s playlistitem %02d %s", channel.YtUsername, jitem+1, item.Snippet.PublishedAt)
				// item.Snippet.PublishedAt channel.YtLast are strings
				// playlistitems/list results are sorted by date desc
				// stop Pages after receiving an item older than YtLast
				if channel.YtLast != "" && item.Snippet.PublishedAt <= channel.YtLast { return ENUFF }
				videos = append(videos, *item.Snippet)
			}
			return nil
		},
	); err!=nil && err != ENUFF {
		return EF("playlistitems/list %v", err)
	}
	sort.Slice(videos, func(i, j int) bool { return videos[i].PublishedAt < videos[j].PublishedAt })
	YtdlCl = ytdl.Client{
		HTTPClient: &http.Client{
			Transport: &UserAgentTransport{
				http.DefaultTransport,
				Config.YtUserAgent,
			},
		},
	}
	for j, v := range videos {
		perr(F(
			"DEBUG %s <%d>/<%d> title [%s] url [youtu.be/%s] published <%s>",
			channel.YtUsername, j+1, len(videos), v.Title, v.ResourceId.VideoId, v.PublishedAt,
		))
		vpatime, err := time.Parse(time.RFC3339, v.PublishedAt)
		if err!=nil { return EF("time.Parse PublishedAt [%s] %v", v.PublishedAt, err) } 
		vinfo, err := YtdlCl.GetVideoContext(Ctx, v.ResourceId.VideoId)
		if err!=nil {
			if _, ok := err.(*ytdl.ErrPlayabiltyStatus); ok {
				// cannot playback and download, status: LIVE_STREAM_OFFLINE, reason: This live event will begin in a few moments.
				if err.(*ytdl.ErrPlayabiltyStatus).Status == "LIVE_STREAM_OFFLINE" && time.Now().Sub(vpatime) > 24*time.Hour {
					perr(F("DEBUG GetVideoContext skipping LIVE_STREAM_OFFLINE youtu.be/%s", v.ResourceId.VideoId))
					continue
				}
				// youtu.be/6L37mxTMxcQ Video unavailable. This video contains content from Beggars Group Digital, who has blocked it in your country on copyright grounds.
				if err.(*ytdl.ErrPlayabiltyStatus).Status == "UNPLAYABLE" {
					tgmsg := tg.Italic("UNPLAYABLE") + NL +
						tg.Esc(tg.F(
							"%s"+NL+"%s %s"+NL+"youtu.be/%s",
							v.Title, channel.TgPerformer, vpatime.Format("2006/01/02"), v.ResourceId.VideoId,
						))
					if _, tgerr := tg.SendMessage(tg.SendMessageRequest{
						ChatId: channel.TgChatId,
						Text: tgmsg,
						LinkPreviewOptions: tg.LinkPreviewOptions{IsDisabled: true},
					}); tgerr!=nil {
						return EF("tg.SendMessage %v", tgerr)
					}
					channel.YtLast = vpatime.Format(time.RFC3339)
					err = Config.Put()
					if err!=nil { perr(F("Config.Put %v", err)) }
					continue
				}
			}
			// can't bypass age restriction: embedding of this video has been disabled
			if err2 := errors.Unwrap(err); err2 != nil && err2.Error() == MsgEmbeddingDisabled {
				tgmsg := tg.Italic(MsgEmbeddingDisabled) + NL +
					tg.Esc(tg.F(
						"%s"+NL+"%s %s"+NL+"youtu.be/%s",
						v.Title, channel.TgPerformer, vpatime.Format("2006/01/02"), v.ResourceId.VideoId,
					))
				if _, tgerr := tg.SendMessage(tg.SendMessageRequest{
					ChatId: channel.TgChatId,
					Text: tgmsg,
					LinkPreviewOptions: tg.LinkPreviewOptions{IsDisabled: true},
				}); tgerr!=nil {
					return EF("tg.SendMessage %v", tgerr)
				}
				channel.YtLast = vpatime.Format(time.RFC3339)
				err = Config.Put()
				if err!=nil { perr(F("Config.Put %v", err)) } 
				continue
			}
			// login required to confirm your age
			if err.Error() == MsgLoginRequired {
				tgmsg := tg.Italic(MsgLoginRequired) + NL +
					tg.Esc(tg.F(
						"%s"+NL+"%s %s"+NL+"youtu.be/%s",
						v.Title, channel.TgPerformer, vpatime.Format("2006/01/02"), v.ResourceId.VideoId,
					))
				if _, tgerr := tg.SendMessage(tg.SendMessageRequest{
					ChatId: channel.TgChatId,
					Text: tgmsg,
					LinkPreviewOptions: tg.LinkPreviewOptions{IsDisabled: true},
				}); tgerr!=nil {
					return EF("tg.SendMessage %v", tgerr)
				}
				channel.YtLast = vpatime.Format(time.RFC3339)
				err = Config.Put()
				if err!=nil { perr(F("Config.Put %v", err)) }
				continue
			}
			return EF("GetVideoContext %#v"+NL+"%#v", err, v)
		}
		vtitle := v.Title
		if TgTitleCleanRe!=nil {
			vtitle = TgTitleCleanRe.ReplaceAllString(vtitle, "")
		}
		if channel.TgTitleUnquote {
			if strings.HasPrefix(vtitle, `"`) && strings.HasSuffix(vtitle, `"`) {
				vtitle = strings.Trim(vtitle, `"`)
			}
			if strings.HasPrefix(vtitle, `«`) && strings.HasSuffix(vtitle, `»`) {
				vtitle = strings.Trim(vtitle, `«`)
				vtitle = strings.Trim(vtitle, `»`)
			}
			for strings.Contains(vtitle, `"`) {
				vtitle = strings.Replace(vtitle, `"`, `«`, 1)
				vtitle = strings.Replace(vtitle, `"`, `»`, 1)
			}
		}
		audioName := F(
			"%04d%02d%02d.%02d%02d%02d.%s",
			vpatime.Year(), vpatime.Month(), vpatime.Day(),
			vpatime.Hour(), vpatime.Minute(), vpatime.Second(),
			v.ResourceId.VideoId,
		)
		var audioFormat ytdl.Format
		for _, f := range vinfo.Formats.WithAudioChannels() {
			if ! strings.HasPrefix(f.MimeType, "audio/mp4") { continue }
			perr(F("DEBUG format size <%dmb> AudioTrack %+v", f.ContentLength>>20, f.AudioTrack))
			if f.AudioTrack != nil && !strings.HasSuffix(f.AudioTrack.DisplayName, " original") { continue }
			if audioFormat.Bitrate == 0 || f.Bitrate > audioFormat.Bitrate {
				perr("DEBUG pick")
				audioFormat = f
			}
		}
		var ytstream io.ReadCloser
		ytstream, _, err = YtdlCl.GetStreamContext(Ctx, vinfo, &audioFormat)
		if err!=nil { return EF("GetStreamContext %v", err) }
		defer ytstream.Close()
		ytstreamthrottled := &ThrottledReader{Reader: ytstream, Bps: int64(audioFormat.Bitrate) * Config.YtThrottle}
		audioSrcFile := F("%s..m4a", audioName)
		audioSrc, err := os.Create(audioSrcFile)
		if err!=nil { return EF("Create [%s] %v", audioSrcFile, err) }
		defer audioSrc.Close()
		t0dl := time.Now()
		copywritten, err := io.Copy(audioSrc, ytstreamthrottled)
		if err!=nil { return EF("copy stream %v", err) }
		if err = audioSrc.Close(); err!=nil {
			perr(F("Close [%s] %v", audioSrcFile, err))
		}
		perr(F(
			"DEBUG downloaded audio size <%dmb> bitrate <%dkbps> duration <%v> in <%v>",
			copywritten>>20, audioFormat.Bitrate>>10, vinfo.Duration, time.Now().Sub(t0dl).Truncate(time.Second),
		))
		if expectsize := int(vinfo.Duration.Seconds()) * audioFormat.Bitrate / 8; copywritten < int64(expectsize/2) {
			return EF("downloaded audio size is less than half of expected")
		}
		audioFile := audioSrcFile
		if Config.FfmpegPath != "" && Config.TgAudioBitrateKbps > 0 {
			perr(F("DEBUG target audio bitrate <%dkbps>", Config.TgAudioBitrateKbps))
			audioFile = F("%s..%dk..m4a", audioName, Config.TgAudioBitrateKbps)
			ffmpegArgs := append(Config.FfmpegGlobalOptions,
				"-i", audioSrcFile,
				"-b:a", F("%dk", Config.TgAudioBitrateKbps),
				audioFile,
			)
			if err = exec.Command(Config.FfmpegPath, ffmpegArgs...).Run(); err != nil {
				return EF("ffmpeg (%s %v) %v", Config.FfmpegPath, ffmpegArgs, err)
			}
			if err = os.Remove(audioSrcFile); err != nil {
				tglog(F("ERROR Remove %s %v", audioSrcFile, err))
			}
		}
		audioSrc, err = os.Open(audioSrcFile)
		if err!=nil { return EF("Open [%s] %v", audioSrcFile, err) }
		defer audioSrc.Close()
		var thumbUrl string
		if v.Thumbnails.Maxres != nil && v.Thumbnails.Maxres.Url != "" {
			thumbUrl = v.Thumbnails.Maxres.Url
		} else if v.Thumbnails.Standard != nil && v.Thumbnails.Standard.Url != "" {
			thumbUrl = v.Thumbnails.Standard.Url
		} else if v.Thumbnails.High != nil && v.Thumbnails.High.Url != "" {
			thumbUrl = v.Thumbnails.High.Url
		} else if v.Thumbnails.Medium != nil && v.Thumbnails.Medium.Url != "" {
			thumbUrl = v.Thumbnails.Medium.Url
		} else {
			return EF("no thumb url")
		}
		var thumbBytes []byte
		thumbBytes, err = downloadFile(thumbUrl)
		if err!=nil { return EF("download thumb url [%s] %v", thumbUrl, err) }
		if thumbImg, thumbImgFmt, err := image.Decode(bytes.NewReader(thumbBytes)); err != nil {
			perr(F("ERROR thumb url [%s] decode %v", thumbUrl, err))
		} else {
			dx, dy := thumbImg.Bounds().Dx(), thumbImg.Bounds().Dy()
			perr(F("DEBUG thumb url [%s] fmt [%s] size <%dkb> res <%dx%d>", thumbUrl, thumbImgFmt, len(thumbBytes)>>10, dx, dy))
			if thumbImgFmt == "webp" {
				thumbPngBuf := new(bytes.Buffer)
				png.Encode(thumbPngBuf, thumbImg)
				thumbBytes = thumbPngBuf.Bytes()
				perr(F("DEBUG thumb url [%s] converted to fmt [png] size <%dkb>", thumbUrl, len(thumbBytes)>>10))
			}
		}
		if ! channel.TgSkipPhoto {
			var tgcover tg.PhotoSize
			if tgmsg, err := tg.SendPhotoFile(tg.SendPhotoFileRequest{
				ChatId: channel.TgChatId,
				FileName: audioName + "..photo",
				Photo: bytes.NewReader(thumbBytes),
			}); err!=nil {
				return EF("ERROR tg.SendPhotoFile %v", err)
			} else {
				for _, p := range tgmsg.Photo {
					if p.Width > tgcover.Width { tgcover = p }
				}
				if tgcover.FileId=="" { return EF("ERROR tg.SendPhotoFile file_id empty") }
				err = tg.DeleteMessage(tg.DeleteMessageRequest{
					ChatId: channel.TgChatId,
					MessageId: tgmsg.MessageId,
				})
				if err!=nil { perr(F("ERROR tg.DeleteMessage %v", err)) }
			}
			photoCaption := tg.BoldUnderline(tg.Esc(vtitle))
			_, err = tg.SendPhoto(tg.SendPhotoRequest{
				ChatId:  channel.TgChatId,
				Photo:   tgcover.FileId,
				Caption: photoCaption,
			})
			if err!=nil { return EF("tg.SendPhoto %v", err) }
		}
		var tgaudio tg.Audio
		if tgmsg, err := tg.SendAudioFile(tg.SendAudioFileRequest{
			ChatId: channel.TgChatId,
			Performer: channel.TgPerformer,
			Title: vtitle,
			Duration: vinfo.Duration,
			Audio: audioSrc,
			Thumb: bytes.NewReader(thumbBytes),
		}); err!=nil {
			return EF("ERROR tg.SendAudioFile %v", err)
		} else {
			tgaudio = tgmsg.Audio
			if err := tg.DeleteMessage(tg.DeleteMessageRequest{
				ChatId: channel.TgChatId,
				MessageId: tgmsg.MessageId,
			}); err!=nil {
				perr(F("ERROR tg.DeleteMessage %v", err))
			}
		}
		if err = audioSrc.Close(); err != nil { perr(F("Close [%s] %v", audioSrcFile, err)) } 
		if err := os.Remove(audioSrcFile); err != nil { perr(F("ERROR Remove [%s] %v", audioSrcFile, err)) }
		audioCaption := tg.Esc(tg.F(
			"%s"+NL+"%s %s"+NL+"youtu.be/%s %s",
			vtitle, channel.TgPerformer, vpatime.Format("2006/01/02"), v.ResourceId.VideoId, vinfo.Duration,
		))
		if _, err := tg.SendAudio(tg.SendAudioRequest{
			ChatId: channel.TgChatId,
			Audio: tgaudio.FileId,
			Caption: audioCaption,
		}); err!=nil {
			return EF("tg.SendAudio %v", err)
		}
		if ! channel.TgSkipDescription {
			var spp []string
			if len(v.Description) < 4000 {
				spp = []string{v.Description}
			} else {
				sep := NL
				var sp string
				srs := strings.Split(v.Description, sep)
				for i, s := range srs {
					sp += s + sep
					if i == len(srs)-1 || len(sp)+len(srs[i+1]) > 4000 {
						spp = append(spp, sp)
						sp = ""
					}
				}
			}
			for _, sp := range spp {
				if strings.TrimSpace(sp)=="" { continue }
				//perr(F("DEBUG spp <%d> [%s]", len(sp), sp))
				_, err = tg.SendMessage(tg.SendMessageRequest{
					ChatId: channel.TgChatId,
					Text: tg.Esc(sp),
					LinkPreviewOptions: tg.LinkPreviewOptions{IsDisabled: true},
				})
				if err!=nil {
					return EF("tg.SendMessage %v", err)
				}
			}
		}
		channel.YtLast = vpatime.Format(time.RFC3339)
		err = Config.Put()
		if err!=nil { return EF("Config.Put %v", err) } 
		if len(videos) > 3 {
			perr(F("DEBUG %s sleeping <%v>", channel.YtUsername, Config.TgPlaylistVideosInterval))
			time.Sleep(Config.TgPlaylistVideosInterval)
		}
	}
	return nil
}

type ThrottledReader struct {
	Reader io.Reader
	Bps int64 // bits per second
}

func (sr *ThrottledReader) Read(p []byte) (int, error) {
	n, err := sr.Reader.Read(p)
	if n > 0 && sr.Bps > 0 {
		time.Sleep(time.Duration(float64(n<<3) / float64(sr.Bps) * float64(time.Second)))
	}
	return n, err
}

func downloadFile(url string) ([]byte, error) {
	resp, err := HttpClient.Get(url)
	if err!=nil { return nil, err }
	defer resp.Body.Close()
	bb := bytes.NewBuffer(nil)
	_, err = io.Copy(bb, resp.Body)
	if err != nil { return nil, err }
	return bb.Bytes(), nil
}

type UserAgentTransport struct {
	Transport http.RoundTripper
	UserAgent string
}

func (uat *UserAgentTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	req.Header.Set("User-Agent", uat.UserAgent)
	return uat.Transport.RoundTrip(req)
}

func AtonListStrings(ss []string) string {
	var aa []string
	for _, s := range ss { aa = append(aa, "["+s+"]") }
	return "( " + strings.Join(aa, " ") + " )"
}

func beats(td time.Duration) int {
	return int(td / BEAT)
}

func fmttime(t time.Time) string {
	ts := F(
		"%d:%02d%02d:%02d%02d",
		t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(),
	)
	// https://pkg.go.dev/time#Time.Zone
	if _, tzoffset := t.Zone(); tzoffset==0 { ts += "+" } else { ts += "-" }
	return ts
}

func perr(msg string) {
	if strings.HasPrefix(msg, "DEBUG") && ! Config.DEBUG { return }
	tnow := time.Now()
	if Config.TgToken!="" { msg = strings.ReplaceAll(msg, Config.TgToken, "[Config.TgToken]") }
	if Config.YtKey!="" { msg = strings.ReplaceAll(msg, Config.YtKey, "[Config.YtKey]") }
	fmt.Fprint(os.Stderr, "<"+fmttime(tnow)+">"+SP+msg+NL)
}

func tglog(msg string) (err error) {
	perr(msg)
	_, err = tg.SendMessage(tg.SendMessageRequest{
		ChatId: Config.TgChatId,
		Text: tg.Esc(msg),
		DisableNotification: true,
		LinkPreviewOptions: tg.LinkPreviewOptions{IsDisabled: true},
	})
	if err!=nil { perr(F("ERROR tglog %v", err)) }
	return err
}

func (config *TgTubeChanConfig) Get() error {
	req, err := http.NewRequest(http.MethodGet, YssClient.Url, nil)
	if err!=nil { return err }
	resp, err := http.DefaultClient.Do(req)
	if err!=nil { return err }
	if resp.StatusCode != 200 { return EF("yss response status %s", resp.Status) }
	rbb, err := io.ReadAll(resp.Body)
	if err!=nil { return err } 
	if err := yaml.Unmarshal(rbb, config); err != nil { return err } 
	//perr(F("DEBUG Config.Get %+v", config)) 
	return nil
}
func (config *TgTubeChanConfig) Put() error {
	//perr(F("DEBUG Config.Put %s %+v", YssClient.Url, config)) 
	rbb, err := yaml.MarshalWithOptions(config, yaml.JSON(), yaml.Flow(false))
	if err!=nil { return err } 
	req, err := http.NewRequest(http.MethodPut, YssClient.Url, bytes.NewBuffer(rbb))
	if err!=nil { return err } 
	resp, err := http.DefaultClient.Do(req)
	if err!=nil { return err }
	if resp.StatusCode != 200 { return EF("yss response status %s", resp.Status) } 
	return nil
}

func init() {
	var err error
	Ctx = context.TODO()
	// https://pkg.go.dev/regexp
	YtChannelRe = regexp.MustCompile(YtChannelReText)
	if YtChannelRe.NumSubexp() != 1 {
		perr("ERROR YtChannelRe regexp must have one subexpression")
		exit(1)
	}
	YssClient.Url = os.Getenv("YssUrl")
	YssClient.Pass = os.Getenv("YssPass")
	if YssClient.Url=="" {
		perr("ERROR YssUrl empty")
		exit(1)
	}
	err = ConfigGet()
	if err!=nil {
		perr(F("ERROR ConfigGet %v", err))
		exit(1)
	}
	ytdl.VisitorIdMaxAge = 33 * time.Minute
	/*
		// https://pkg.go.dev/github.com/kkdai/youtube/v2/#pkg-variables
		ytdl.IOSClient = ytdl.ClientInfo{
			Name: "IOS",
			Version: "19.49.7",
			Key: "AIzaSyAO_FJ2SlqU8Q4STEHLGCilw_Y9_11qcW8",
			UserAgent: "com.google.ios.youtube/19.49.7 (iPhone16,2; U; CPU iOS 17_5_1 like Mac OS X;)",
			DeviceModel: "iPhone16,2",
		}
	*/
	// WebClient AndroidClient AndroidVRClient IOSClient EmbeddedClient
	//ytdl.DefaultClient = ytdl.IOSClient
	rand.Seed(time.Now().UnixNano())
}

func main() {
	sigterm := make(chan os.Signal, 1)
	signal.Notify(sigterm, syscall.SIGTERM)
	go func(sigterm chan os.Signal) {
		<-sigterm
		tglog(F("%s sigterm", os.Args[0]))
		exit(1)
	}(sigterm)
	for {
		err := ConfigGet()
		if err!=nil {
			perr(F("ERROR ConfigGet %v", err))
			exit(1)
		}
		ticker := time.NewTicker(Config.Interval)
		err = TgGetUpdates()
		if err!=nil {
			tglog(F("ERROR TgGetUpdates %v", err))
		}
		if time.Since(Config.YtCheckLast) > Config.YtCheckInterval {
			channels := Config.Channels
			rand.Shuffle(len(channels), func(i, j int) {
				channels[i], channels[j] = channels[j], channels[i]
			})
			for jchannel, _ := range channels {
				channel := &channels[jchannel]
				if channel.Suspend {
					perr(F("DEBUG %s suspended", channel.YtUsername))
					continue
				} else {
					perr(F("DEBUG %s", channel.YtUsername))
				}
				err = processYtChannel(channel)
				if err != nil { tglog(F("ERROR %s %v", channel.YtUsername, err)) }
				Config.YtCheckLast = time.Now()
				if err := Config.Put(); err != nil {
					perr(F("ERROR Config.Put %v", err))
				}
			}
		}
		//perr("DEBUG sleeping")
		<-ticker.C
	}
	return
}

