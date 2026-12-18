package app

import (
	"crypto/sha256"
	"fmt"
	"strconv"

	"netease-music-mygo/internal/music"
)

// unread is n as a conversation's count.
func unread(n int) *int { return &n }

// sid is NetEase's number n as a source's ID.
func sid(n int64) string {
	if n <= 0 {
		return ""
	}
	return strconv.FormatInt(n, 10)
}

// nid is a source's ID as NetEase's number, 0 for none.
func nid(id string) int64 {
	n, _ := strconv.ParseInt(id, 10, 64)
	return n
}

// A missing recipient was returned as a system user with an empty ID.
func privateTextMessage(id, at int64, from music.User, text string) music.PrivateMessage {
	key := sid(id)
	return music.PrivateMessage{ID: key, To: music.User{System: true}, Key: key, Time: at, From: from, Text: text, EchoText: text}
}

func privateSong(id, name string) music.Track {
	return music.Track{Source: music.NetEase, ID: id, Name: name, URL: "https://music.163.com/song?id=" + id, Thread: "R_SO_4_" + id}
}

func privateAlbum(id string, tracks []music.Track) *music.AlbumPage {
	return &music.AlbumPage{Album: music.Album{ID: id, Thread: "R_AL_3_" + id, URL: "https://music.163.com/album?id=" + id}, Tracks: tracks}
}

func privatePlaylist(id string, tracks []music.Track) *music.Playlist {
	return &music.Playlist{ID: id, Thread: "A_PL_0_" + id, URL: "https://music.163.com/playlist?id=" + id, Tracks: tracks}
}

// Messages without a server ID use the digest of the original body.
func privateBodyKey(body string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(body))) }

// Keep the picker order and image URLs stable in offline views.
var privateTestEmoji = []music.SmallEmoji{
	{Marker: "[多多大笑]", URL: "https://p1.music.126.net/V4m7SdpzgrPfjJWaTu3xSQ==/109951163626285326.jpg"},
	{Marker: "[多多耍酷]", URL: "https://p1.music.126.net/x5mZknOpJNzKC7LS0zv2iA==/109951163626286808.jpg"},
	{Marker: "[多多比耶]", URL: "https://p1.music.126.net/BqJoqXngUpIZ3pq_Fvrvbw==/109951163626291112.jpg"},
	{Marker: "[多多大哭]", URL: "https://p1.music.126.net/XuQpmBaIzQ6uJ3mtmSBESQ==/109951163626288209.jpg"},
	{Marker: "[多多瞌睡]", URL: "https://p1.music.126.net/WfFex7GPSUiuIKE8anlcbA==/109951163626285332.jpg"},
	{Marker: "[多多难过]", URL: "https://p1.music.126.net/yaiHLfm4mpIMqu9NaJwnIA==/109951163626282475.jpg"},
	{Marker: "[多多笑哭]", URL: "https://p1.music.126.net/UG4mAEogOWZRhjlxBRHDTw==/109951163626295026.jpg"},
	{Marker: "[多多可怜]", URL: "https://p1.music.126.net/od41_QdeiOwB2i9Tuk0h-Q==/109951163626289680.jpg"},
	{Marker: "[多多无语]", URL: "https://p1.music.126.net/8x10ArHD1deDphGZ-_WfVw==/109951163626291589.jpg"},
	{Marker: "[多多捂脸]", URL: "https://p1.music.126.net/3NOXs8vDoAsZWTF_3O0zrQ==/109951163626287335.jpg"},
	{Marker: "[多多亲吻]", URL: "https://p1.music.126.net/2zaHfDaWioE7V-CLH7kMQQ==/109951163626285824.jpg"},
	{Marker: "[多多调皮]", URL: "https://p1.music.126.net/ZGF1A6bKMuFyW3qXK-tZjw==/109951163626288207.jpg"},
	{Marker: "[西西心动]", URL: "https://p1.music.126.net/3-uHZ9cyQNXZh9Bu7e21TQ==/109951163626284860.jpg"},
	{Marker: "[西西发怒]", URL: "https://p1.music.126.net/KMCVtbMU2vgjG3SiCBlRNg==/109951163626291586.jpg"},
	{Marker: "[西西惊讶]", URL: "https://p1.music.126.net/vegDCq0l-hXeZZLb8ks8qw==/109951163626290613.jpg"},
	{Marker: "[西西奸笑]", URL: "https://p1.music.126.net/X8dYyhEH_5O7liwCyOueZg==/109951163626285329.jpg"},
	{Marker: "[西西晕了]", URL: "https://p1.music.126.net/WrzdxYPaj-YnKPsjIY0rEw==/109951163626294527.jpg"},
	{Marker: "[西西机智]", URL: "https://p1.music.126.net/1zU_MqYm-HVsMZF8kU_xLw==/109951163626295022.jpg"},
	{Marker: "[西西惊吓]", URL: "https://p1.music.126.net/pc3WJ0iLPYZLWExXW-UZdQ==/109951163626292571.jpg"},
	{Marker: "[西西流汗]", URL: "https://p1.music.126.net/R0iMN1AqBe5hDKWPSO3Dug==/109951163626281959.jpg"},
	{Marker: "[西西呕吐]", URL: "https://p1.music.126.net/E4CO8ilH6Q5Pb829Nv0Xvg==/109951163626287760.jpg"},
	{Marker: "[西西再见]", URL: "https://p1.music.126.net/Vn3cObjyvp_RT_lNeP4s0g==/109951163626290116.jpg"},
	{Marker: "[西西疑问]", URL: "https://p1.music.126.net/QRiFigltORAlbhZfgOqu4w==/109951163626285827.jpg"},
	{Marker: "[大笑]", URL: "https://s1.music.126.net/style/web2/emt/emoji_86.png", Classic: true},
	{Marker: "[可爱]", URL: "https://s1.music.126.net/style/web2/emt/emoji_85.png", Classic: true},
	{Marker: "[憨笑]", URL: "https://s1.music.126.net/style/web2/emt/emoji_359.png", Classic: true},
	{Marker: "[色]", URL: "https://s1.music.126.net/style/web2/emt/emoji_95.png", Classic: true},
	{Marker: "[亲亲]", URL: "https://s1.music.126.net/style/web2/emt/emoji_363.png", Classic: true},
	{Marker: "[惊恐]", URL: "https://s1.music.126.net/style/web2/emt/emoji_96.png", Classic: true},
	{Marker: "[流泪]", URL: "https://s1.music.126.net/style/web2/emt/emoji_356.png", Classic: true},
	{Marker: "[亲]", URL: "https://s1.music.126.net/style/web2/emt/emoji_362.png", Classic: true},
	{Marker: "[呆]", URL: "https://s1.music.126.net/style/web2/emt/emoji_352.png", Classic: true},
	{Marker: "[哀伤]", URL: "https://s1.music.126.net/style/web2/emt/emoji_342.png", Classic: true},
	{Marker: "[呲牙]", URL: "https://s1.music.126.net/style/web2/emt/emoji_343.png", Classic: true},
	{Marker: "[吐舌]", URL: "https://s1.music.126.net/style/web2/emt/emoji_348.png", Classic: true},
	{Marker: "[撇嘴]", URL: "https://s1.music.126.net/style/web2/emt/emoji_353.png", Classic: true},
	{Marker: "[怒]", URL: "https://s1.music.126.net/style/web2/emt/emoji_361.png", Classic: true},
	{Marker: "[奸笑]", URL: "https://s1.music.126.net/style/web2/emt/emoji_341.png", Classic: true},
	{Marker: "[汗]", URL: "https://s1.music.126.net/style/web2/emt/emoji_97.png", Classic: true},
	{Marker: "[痛苦]", URL: "https://s1.music.126.net/style/web2/emt/emoji_346.png", Classic: true},
	{Marker: "[惶恐]", URL: "https://s1.music.126.net/style/web2/emt/emoji_354.png", Classic: true},
	{Marker: "[生病]", URL: "https://s1.music.126.net/style/web2/emt/emoji_350.png", Classic: true},
	{Marker: "[口罩]", URL: "https://s1.music.126.net/style/web2/emt/emoji_351.png", Classic: true},
	{Marker: "[大哭]", URL: "https://s1.music.126.net/style/web2/emt/emoji_357.png", Classic: true},
	{Marker: "[晕]", URL: "https://s1.music.126.net/style/web2/emt/emoji_355.png", Classic: true},
	{Marker: "[发怒]", URL: "https://s1.music.126.net/style/web2/emt/emoji_115.png", Classic: true},
	{Marker: "[开心]", URL: "https://s1.music.126.net/style/web2/emt/emoji_360.png", Classic: true},
	{Marker: "[鬼脸]", URL: "https://s1.music.126.net/style/web2/emt/emoji_94.png", Classic: true},
	{Marker: "[皱眉]", URL: "https://s1.music.126.net/style/web2/emt/emoji_87.png", Classic: true},
	{Marker: "[流感]", URL: "https://s1.music.126.net/style/web2/emt/emoji_358.png", Classic: true},
	{Marker: "[爱心]", URL: "https://s1.music.126.net/style/web2/emt/emoji_33.png", Classic: true},
	{Marker: "[心碎]", URL: "https://s1.music.126.net/style/web2/emt/emoji_34.png", Classic: true},
	{Marker: "[钟情]", URL: "https://s1.music.126.net/style/web2/emt/emoji_303.png", Classic: true},
	{Marker: "[星星]", URL: "https://s1.music.126.net/style/web2/emt/emoji_309.png", Classic: true},
	{Marker: "[生气]", URL: "https://s1.music.126.net/style/web2/emt/emoji_314.png", Classic: true},
	{Marker: "[便便]", URL: "https://s1.music.126.net/style/web2/emt/emoji_89.png", Classic: true},
	{Marker: "[强]", URL: "https://s1.music.126.net/style/web2/emt/emoji_13.png", Classic: true},
	{Marker: "[弱]", URL: "https://s1.music.126.net/style/web2/emt/emoji_372.png", Classic: true},
	{Marker: "[拜]", URL: "https://s1.music.126.net/style/web2/emt/emoji_14.png", Classic: true},
	{Marker: "[牵手]", URL: "https://s1.music.126.net/style/web2/emt/emoji_379.png", Classic: true},
	{Marker: "[跳舞]", URL: "https://s1.music.126.net/style/web2/emt/emoji_380.png", Classic: true},
	{Marker: "[禁止]", URL: "https://s1.music.126.net/style/web2/emt/emoji_374.png", Classic: true},
	{Marker: "[这边]", URL: "https://s1.music.126.net/style/web2/emt/emoji_262.png", Classic: true},
	{Marker: "[爱意]", URL: "https://s1.music.126.net/style/web2/emt/emoji_106.png", Classic: true},
	{Marker: "[示爱]", URL: "https://s1.music.126.net/style/web2/emt/emoji_376.png", Classic: true},
	{Marker: "[嘴唇]", URL: "https://s1.music.126.net/style/web2/emt/emoji_367.png", Classic: true},
	{Marker: "[狗]", URL: "https://s1.music.126.net/style/web2/emt/emoji_81.png", Classic: true},
	{Marker: "[猫]", URL: "https://s1.music.126.net/style/web2/emt/emoji_78.png", Classic: true},
	{Marker: "[猪]", URL: "https://s1.music.126.net/style/web2/emt/emoji_100.png", Classic: true},
	{Marker: "[兔子]", URL: "https://s1.music.126.net/style/web2/emt/emoji_459.png", Classic: true},
	{Marker: "[小鸡]", URL: "https://s1.music.126.net/style/web2/emt/emoji_450.png", Classic: true},
	{Marker: "[公鸡]", URL: "https://s1.music.126.net/style/web2/emt/emoji_461.png", Classic: true},
	{Marker: "[幽灵]", URL: "https://s1.music.126.net/style/web2/emt/emoji_116.png", Classic: true},
	{Marker: "[圣诞]", URL: "https://s1.music.126.net/style/web2/emt/emoji_411.png", Classic: true},
	{Marker: "[外星]", URL: "https://s1.music.126.net/style/web2/emt/emoji_101.png", Classic: true},
	{Marker: "[钻石]", URL: "https://s1.music.126.net/style/web2/emt/emoji_52.png", Classic: true},
	{Marker: "[礼物]", URL: "https://s1.music.126.net/style/web2/emt/emoji_107.png", Classic: true},
	{Marker: "[男孩]", URL: "https://s1.music.126.net/style/web2/emt/emoji_0.png", Classic: true},
	{Marker: "[女孩]", URL: "https://s1.music.126.net/style/web2/emt/emoji_1.png", Classic: true},
	{Marker: "[蛋糕]", URL: "https://s1.music.126.net/style/web2/emt/emoji_337.png", Classic: true},
	{Marker: "[18]", URL: "https://s1.music.126.net/style/web2/emt/emoji_186.png", Classic: true},
	{Marker: "[圈]", URL: "https://s1.music.126.net/style/web2/emt/emoji_312.png", Classic: true},
	{Marker: "[叉]", URL: "https://s1.music.126.net/style/web2/emt/emoji_313.png", Classic: true},
}
