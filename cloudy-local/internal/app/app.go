package app

import (
	"os"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"netease-music-mygo/internal/diag"
	"netease-music-mygo/internal/discord"
	"netease-music-mygo/internal/music"
	"netease-music-mygo/internal/player"
	v12plugin "netease-music-mygo/internal/plugin"
	"netease-music-mygo/internal/source/qq"
	"netease-music-mygo/internal/sourceplugin"
	"netease-music-mygo/internal/store"
)

type pageKind int

const (
	pageHome pageKind = iota
	pageDaily
	pageCharts
	pagePlaylist
	pageSearch
	pageFM
	pageArtist
	pageAlbum
	pageUser
	pagePodcast
	pagePodcasts
	pageDownloads
	pageRecent
	pageCloud
	pageStyle // the day's songs in the styles picked
	pageLocal // the listener's own music, in the folders they chose
	pageWeek  // 本周听歌排行, the songs played most in the last seven days
	// pageHistoryDaily shows the past daily recommendations NetEase keeps.
	pageHistoryDaily
	pageQQDaily
)

type route struct {
	page pageKind
	// ref is the playlist, artist, album, user or podcast the page shows.
	ref music.Ref
	// query and kind are what a search page searched for.
	query string
	kind  music.SearchKind
}

// app is the state both windows show. Everything in it is read and changed
// on the main thread: by the views, and by goroutines through post.
type app struct {
	lastDisplay       displayView
	displayGuideOpen  bool
	onboardingOpen    bool
	onboardingStep    int
	watchdog          *uiStallWatchdog
	plugins           pluginManager
	pluginUI          pluginView
	qqClient          *qq.Client
	qqRef             *qq.RefSource
	v12Plugins        *v12plugin.Manager
	v12UI             v12PluginView
	pluginBackdrops   *pluginBackdropManager
	hostHWND          uintptr
	mainHidden        bool
	mainOccluded      bool
	mainDirty         bool
	occStop           chan struct{}
	blurBackdropTimer *time.Timer
	peerTracks        *peerTrackCache
	sourcesUI         sourcesUIState
	multiMedia        *fallbackMedia
	furiganaState     furiganaDownloadState
	furiganaCache     map[sweepKey][]furiganaRuby
	// scrobbleStart is the song whose start NetEase was told, for its end
	// to follow (scrobble.go); zero when none.
	scrobbleStart music.ScrobblePlay

	savingCover bool // a cover fetch or save dialog is already in progress

	// automation is the socket tools on this computer operate the app
	// through, always (automation_server.go).
	automation *automationServer

	// presence shows on Discord what plays (presence.go), nil without.
	presence *discord.Client

	// together is the 一起听 room the listener is in, if any (together.go).
	together togetherState

	win   *mygo.Window
	notch *notch
	tray  *mygo.Tray // the icon in the menu bar or notification area, while it shows
	art   *artCache
	pl    *player.Player
	pal   palette

	trayPopup trayPopupWindow // Windows' independent, short-lived tray menu
	// trayPopupGlass is whether it is glass, over trayBackdrop, the desktop
	// under it; trayPopupDone stops watching for a press outside it, and
	// trayPopupClosed is when a press outside last closed it.
	trayPopupGlass  bool
	trayPopupEnter  bool
	trayPopupOrigin ui.Point
	trayBackdrop    *ui.Bitmap
	trayPopupDone   chan struct{}
	trayPopupClosed time.Time

	// thumbsAt is what the taskbar thumbnail shows (thumbbar.go),
	// thumbDark whether the taskbar is dark, and altTab whether Alt+Tab is
	// open (thumbswitch_windows.go).
	thumbsAt  *thumbState
	thumbDark bool
	altTab    bool

	route   route
	history []route
	forward []route // the pages gone back from, the last first to go to

	profile    *music.Account
	accountGen int // rejects results from an earlier login, including the same account
	// loginDone is closed as another login takes the place of the one in
	// accountGen: work sent in steps stops, not to go on as another account.
	loginDone chan struct{}
	// privAsked is when NetEase was last asked what may be played of a
	// song, and queueRechecked when the queue was (playable_recheck.go).
	privAsked map[music.Ref]time.Time
	// privKnown is what NetEase last said may be played of songs, by ID,
	// for lists kept without it (the listening ledger).
	privKnown map[music.Ref]playbackHint
	// vip is the memberships of who is signed in, the highest first
	// (vip_tags.go).
	vip []music.MemberPlan
	// vipKnown is whether vip is what NetEase said for this sign-in, rather
	// than not asked yet or not answered: only then are levels locked.
	vipKnown bool
	// openWithOn is whether Cloudy is among the apps that open songs, as
	// the settings last asked the system; nil, not asked yet.
	openWithOn     *bool
	queueRechecked time.Time
	mine, saved    []music.Playlist   // the listener's playlists, of their account's source: made, and saved
	savingPl       map[music.Ref]bool // the playlists whose saving or its end is on its way
	recPlaylists   []music.Playlist   // the day's playlists picked for the listener
	recOpen        bool               // 今日为你推荐 shows all of them
	myAlbums       []music.Album      // saved at the account's source
	myAlbumsErr    string
	myAlbumsBusy   bool
	login          loginState
	lm             loginMotion
	accountOpen    bool      // the dropdown of the account row shows
	accountMenuH   float32   // the account menu's full height, as last laid out
	accountShut    time.Time // when a press outside put the account menu away
	dm             privateMessagesState
	naming         nameDialog              // the name of a playlist asked for
	deleting       deleteDialog            // whether to delete a playlist, asked
	signingOut     bool                    // whether to sign out, asked
	aggPlaylists   *aggPlaylistStore       // local cross-source aggregated playlists
	aggCollapsed   bool                    // whether the aggregated playlists group is folded in sidebar
	linkImport     playlistLinkImportState // import tracks from external playlist/video links
	liked          map[music.Ref]bool      // the songs the listener likes
	likeEdits      map[music.Ref]*likeEdit
	likeNext       time.Time                // earliest next individual song request
	hearts         []store.Heart            // given here lately, nil until read
	likeRevision   int                      // local edits newer than a personal-data request
	likeBatches    int                      // bulk requests still being sent
	orderEdits     map[music.Ref]*orderEdit // the moves of songs in playlists on their way
	songDrag       songDrag
	orderGlide     int // frames until the list glides to its songs, to be ordered
	orderRevision  int // counts the moves of songs
	librarySync    librarySync
	playlistAt     map[music.Ref]time.Time
	redCounts      map[music.Ref]*redCountState
	leaves         map[string][]*rowLeave // rows on their way out of lists (list_leave.go)
	queueTakeOut   []music.Track          // songs to take out of the queue as it is built next
	queueRowsBuilt bool                   // a queue's rows were built this frame, to take them out with
	trackSeen      trackSeen              // what the list of songs showed last (track_leave.go)
	tracksLeaving  bool                   // songs are leaving the list of songs
	seen           map[string]*keyedSeen  // what keyed lists showed last (list_leave.go)
	chorus         chorusState            // where songs' choruses are (chorus.go)
	cadenza        cadenzaState           // 心象's layouts and choruses (ui_stage_cadenza.go)
	toast          string                 // a message to show once
	toastAs        string                 // what the toast says the state of, to take the place of the last
	picked         pickedUp               // the song a login picked up, waiting to play

	// The episodes the listener likes, and doesn't, as far as NetEase has
	// answered, and those asked about: see ui_like.go.
	likedPrograms, askedPrograms map[music.Ref]bool // by the episode's Ref

	daily             []music.Track
	dailySpin         spinState // the record on the daily card
	dailyBars         barState  // the bars on its play button
	qqDaily           []music.Track
	qqDailySpin       spinState // the record on the QQ daily card
	qqDailyBars       barState  // the bars on QQ daily play button
	qqRecPlaylists    []music.Playlist
	pickBars          barState // the bars by the song playing on it, or on the style card
	featured          []music.Playlist
	playlistFilter    int
	playlistPill      ui.Rect
	filteredPlaylists [len(playlistFilters)]*playlistBrowseData
	charts            []music.Playlist
	homeErr           string
	homeLoading       bool
	homeGen           int       // counts loads of the home page, to drop what an old one gives
	homeAt            time.Time // when what the home page shows was asked for

	playlists   map[music.Ref]*music.Playlist
	loadingPl   map[music.Ref]bool
	plErr       map[music.Ref]string
	artists     map[music.Ref]*artistData
	artistTab   int // what an artist's page lists: artistHot, artistLatest, artistAlbums or artistEvents
	albums      map[music.Ref]*albumData
	users       map[music.Ref]*userData
	podcasts    map[music.Ref]*podcastData
	podcastTab  *podcastTab // the podcasts tab's lists
	trackList   ui.ListState
	trackLayout trackRowLayout
	trackRow    []int // the row of trackList each song shown is at
	groupRow    []int // the row of trackList each album's title is at, sorted by album
	batch       batchSelection
	// Where the page and the sidebar are scrolled, kept while Now Playing
	// covers them, unbuilt.
	pageScroll ui.ScrollState
	// listScroll is where the list of songs is scrolled, which its floating
	// buttons glide (listFloats); listBox is where it shows, and listLocate
	// the row it glides to, to be set right where the glide fell short, or
	// -1.
	listScroll ui.ScrollState
	listBox    ui.Rect
	listLocate int
	listAim    int // the row a glide is to head for, once it knows where it starts, or 0
	listWait   int // frames until then
	navScroll  ui.ScrollState
	scrolled   route // the page trackList and pageScroll are of

	mineCollapsed, savedCollapsed bool
	mineSidebar                   mineSidebar
	albumsCollapsed               bool
	qqPlaylists                   []music.Playlist
	qqLiked                       map[music.Ref]bool
	qqLikesLoaded                 bool
	qqLikesLoading                bool
	qqGen                         int
	qqGuessDisliked               map[string]bool
	heartDisliked                 map[music.Ref]bool
	qqPlGen                       int
	qqPlAt                        time.Time
	qqPlCollapsed                 bool
	qqPlExpanded                  *bool
	mineView                      mineView // the search on the listener's page, and the kinds opened on it

	query        string
	searchBox    ui.Handle
	filterBox    ui.Handle             // the search among a playlist's songs
	searches     map[route]*searchData // the results of each search, by its page
	pageSeen     map[route]time.Time   // when each page kept loaded last showed (trimPageCaches)
	searched     route                 // the search last shown, which the sidebar goes back to
	suggestions  suggestState          // what the search field's query may be after
	suggestShown suggestShown          // what the search field's popup showed last, as it goes

	songRecognition recognitionView
	recognized      recognizedSongs

	nowPlaying  bool
	npFull      bool       // Now Playing taking the whole screen
	fullHintAt  time.Time  // when the bubble telling of F11 first showed in this run
	sysAccent   string     // the desktop's accent as #RRGGBB, "" where it has none
	sysOpaque   bool       // the desktop asks for opaque surfaces: Windows's transparency effects off
	npOpen      bool       // Now Playing as it last showed: open or not
	npChangedAt time.Time  // when it last opened or closed
	mem         memRelease // memory given back when the app is quiet (releaseSoon)
	npPane      int        // paneLyrics, paneQueue, paneStage, paneAnalysis, paneProgram, paneCaptions, paneWall or paneWiki
	// npComments is whether the comments are out, in their drawer at
	// the right of Now Playing (ui_comment_drawer.go).
	npComments bool
	npDrawer   float32 // how far out the drawer is, eased, 0 to 1
	// an is the analysis pane's state (ui_analysis.go), anScrub its
	// progress bar's.
	an           anView
	anScrub      scrubState
	npPaneTop    float32 // how far the cover beside the pane starts below its top
	lyricScroll  ui.ScrollState
	lyricGlide   lyricGlide
	lyricWheel   float32   // the wheel over a lyric value, short of a step
	lyricWheelAt time.Time // when it last turned, its value not kept yet
	lyricAt      int
	lyricDots    lyricDots // the dots through a break in the lyrics (#428)
	lyricTrack   music.TrackKey
	// lyricClock follows where the music is as the line sung is lit, and
	// sweepLaid are the lines lit so laid out to be, the latest first:
	// Now Playing's and the desktop lyrics' (lyric_sweep.go); deskClock
	// is lyricClock for the desktop lyrics, whose frames come at times
	// of their own.
	lyricClock lyricClock
	// chisu is the page 尺素 last laid out, and chisuCam its camera.
	chisu    *chisuPage
	chisuCam chisuCam
	// scene is what 换景 keeps between frames.
	scene sceneState
	// sweepLaid caches laid-out lyric lines (sized past a typical viewport's
	// visible lines so annotated furigana songs never thrash DirectWrite).
	sweepLaid  [64]*sweepLayout
	lyricCache *lyricCache
	deskClock  lyricClock
	// deskLit is how many characters of the line sung standing on the
	// desktop have been sung, while it is laid out, or -1 (deskColumn).
	deskLit float32
	// sweepPosFixed is where the music is, for lyricNow, in tests without a player.
	sweepPosFixed time.Duration
	queueList     ui.ListState
	queueAt       int           // the row of the queue pane last scrolled to, -1 while it is hidden
	more          moreState     // what 1.2.13's additions keep (more_state.go)
	loginKnown    *bool         // whether the app starts at login, once asked
	sideDragging  bool          // the sidebar's edge is being dragged
	shownTracks   []music.Track // the songs the page lists now, for choosing among them
	recent        recentState   // the songs played on this computer
	cloud         cloudState    // the listener's music cloud drive
	up            uploadState   // the songs going up to the cloud drive
	outputList    outputList    // the audio outputs, as last listed
	comments      commentState
	tabCount      rollState // the count on the comments' tab, as it rolls

	fmMode        int // the FM mode chosen, in fmModes
	fmCoversState fmCoverStack
	radioStarting string        // the radio asked for its first songs, or ""
	playGen       int           // counts what was asked to play once loaded (play_request.go)
	playlistPlay  *playlistPlay // the playlist to play once it has loaded, if one is

	volume      float64
	volumeOpen  bool        // the volume popover of the player bar shows
	volumeHover hoverOpen   // how the pointer opened it, and when it last was over it
	effects     effectsView // the pane of the sound effects
	auto        autoState   // the effects chosen for the song playing
	mutedFrom   float64
	volumeSave  *time.Timer // keeps the volume a moment after it last moved

	rowBars barState
	// underTop and underBottom say whether the page has content under its
	// bars, which show their scroll edges then.
	underTop, underBottom bool
	barScrub              scrubState
	npScrub               scrubState
	glowColor             ui.Color     // the color of Now Playing's glow, from the cover's
	menu                  paneMenu     // the menu open, if one is (ui_pane.go)
	npPill                ui.Rect      // where the tab chosen is, in the row of tabs
	barBox                ui.Rect      // where the player bar is, which Now Playing grows from
	barSpot, npSpot       flightSpot   // what stays as it grows, in the bar and in the view
	npK                   float32      // how far Now Playing has opened, from 0 to 1
	npCoverScale          float32      // how its cover stands, which the flight lands at
	motion                int          // how much the app moves, in this frame
	mk                    motionKit    // what the motion of the app keeps from frame to frame (motion_kit.go)
	reveal                *themeReveal // light turning dark or back, revealed from the control (theme_reveal.go)
	dialogScaling         bool         // the dialog being built grows in (scalingBody)
	dialogsUp             int          // how many dialogs this frame built so far
	dialogFlying          bool         // the dialog being built flies out of what opened it, dialogFlyK of the way
	dialogFlyK            float32
	playFlies             func(ui.Element)  // what hides the play button being built as it flies
	pageDir               int               // the way the page last changed: 1 in, -1 back, 0 across
	feedback              feedbackState     // the message being written, in the settings
	roam                  *roamer           // what deals the songs of styles
	deskWin, miniWin      *mygo.Window      // the windows that float, once opened
	splashed              bool              // the record has come in, as the app started
	splashAt              time.Time         // when it started to
	appIconKey            string            // which icon the taskbar or Dock was given (syncAppIcon)
	customIconAt          time.Time         // when the listener's own icon was last chosen, to read it again
	miniScrub             scrubState        // the progress of the mini window
	startupCache          startupCacheState // local snapshot + playlist disk LRU cache
	booting               bool
	pendingPost           []func()
	morph                 floatMorph         // the player on its way to or from it
	deskBtn               ui.Rect            // the player bar's button of the desktop lyrics, while it shows
	deskFly               deskFlight         // the desktop lyrics on their way out of it or back
	deskLineAt            ui.Rect            // where the desktop lyrics laid out their line last
	deskStood             []deskStood        // where the standing lyrics laid out each character last
	deskSlider            deskSlideState     // how far the desktop lyrics' long line has slid (desk_scroll.go)
	pageImg               pageImageState     // the main window's own background picture, as loaded
	pageImgOut            pageImageState     // the picture that was the background, fading out as none is chosen
	pageGallery           pageGallery        // the pictures kept for it, in a gallery (page_gallery.go)
	desk                  deskState          // the desktop lyrics' unlock button, and what they keep out of the way of
	taskbar               taskbarLyricsState // independent transparent taskbar lyrics overlay (ui_taskbar_lyrics.go)
	sleep                 sleepState         // the timer that pauses the music
	releasePlaybackAwake  func()
	keys                  shortcutState      // the global keys and the menu keys
	spin                  discState          // how far the bar's cover has turned
	npPointer             bool               // the pointer is over Now Playing
	headAt                ui.Rect            // where the cover of the page's header is
	cameFrom              cardOrigin         // the card this page was opened from
	restoreY              float32            // how far to scroll the page coming back
	keeps                 []pageKeep         // how the pages back and forward were left (nav_keep.go)
	keepRow               int                // the row of trackList to show at the top, coming back, or 0
	dlLayout              downloadLayoutView // the settings' rows of how downloads are laid out
	selectPlain           bool               // paneSelect is a value and its ⌄, as the settings' rows have it
	localFiles            atomic.Value       // the listener's files the player plays songs from (local_match.go)
	plView                plView             // how the playlist open is searched and sorted
	headGone              float32            // how far the page's header has scrolled away
	rowsRoute             route              // the page whose list last came in
	rowsAt                time.Time          // when it started to
	rowsPending           bool               // waiting for trackList's first layout
	rowsWaited            time.Time          // since when
	rowsStart, rowsCount  int                // the first song and count in the entrance batch
	sideColor             ui.Color           // what the sidebar shows, as it eases
	flight                coverFlight        // a cover on its way to the page it opens
	heldRoute             route              // the page opened from a card
	heldURL               string             // and the cover the card gave it
	playSpot              ui.Rect            // where the play button last built is
	backdropCache         backdropCache      // the backdrop of Now Playing, as last painted
	pageGlass             pageGlass          // the cover the cover backgrounds show, as it changes
	windowMaterial        mygo.Vibrancy
	npArt                 *artwork     // the cover whose colors Now Playing shows
	npCoverState          coverState   // the cover of Now Playing, as it is tilted and flicked
	wallState             wallState    // the wall of the queue's covers, as it is dragged
	quiet                 quietState   // the quiet parts of the song playing, for its hot comments
	captions              captionState // the episode playing's captions, and the model that writes them
	automix               automixState // the models of smart transitions, and the helper running them
	sig                   playerSig
	quitting              bool

	settings      settings
	settingsView  settingsView // the settings panel
	shownLines    shownCache   // the lyrics shown, without credits if hidden
	dailyRecCache struct {
		mode      string
		ncmLen    int
		qqLen     int
		ncmHead   *music.Playlist
		qqHead    *music.Playlist
		ncmFirst  string
		qqFirst   string
		playlists []music.Playlist
	}
	update      updateState     // the update pane, and the update it found
	whatsNew    whatsNewState   // what the version updated to brought, said once
	support     supportState    // the support page (支持 Cloudy), under 关于
	cacheUsed   int64           // the bytes the song cache takes, -1 until measured
	otherUsed   int64           // and the pictures' (art_disk.go)
	updates     bool            // the update plugin is used (useUpdater)
	fontList    []uiFont        // the fonts on offer here (fontChoices)
	fontsLoaded map[string]bool // the fonts of files registered, by id (loadFont)

	// The songs saved to disk, the ones on their way there, and where both
	// are kept.
	dl  downloadState
	lib localLibrary
	// The covers the listener chose for their playlists and songs.
	ownCovers ownCovers
	opened    *openedFiles // the songs opened with Cloudy, coming in

	restored     bool        // playback picked up where it was left
	savedSession string      // the session as last kept
	sessionDue   bool        // a save of the session is due
	resume       resumeState // where playlists were left (#145)

	style         styleState   // the day's songs in the styles picked
	deck          deckState    // the home page's calendar of the daily and style cards
	week          weekState    // what 听歌周报 shows: its tab, and the past week picked
	listen        listenState  // 听歌账本: every play, by week (listen_log.go)
	hist          historyDaily // the past daily recommendations NetEase keeps
	deckDrawer    bool         // the settings' drawer of what the calendar holds is open
	deckSort      deckSort     // a page dragged to a new place in that drawer
	deckSwap      deckSwap     // a page on its way between its lists there
	sideDrawer    bool         // the settings' drawer of what the sidebar shows is open
	sideSort      sideSort     // an item dragged to a new place in it
	homeDrawer    bool         // the settings' drawer of the home page's sections is open
	homeSort      sideSort     // a section dragged to a new place in it
	queueAdding   bool         // the queue's drawer of playlists to add it to is open
	radar         radarState   // NetEase's radars on the home page
	lyricDownload lyricDownloadState
	progressAt    progressShown // what the taskbar button last showed of the song
}

var postMu sync.Mutex

// post runs fn on the main thread and redraws both windows. While the main
// window is still being constructed during startup (a.booting), callbacks are
// queued and flushed as soon as a.win is ready so artCache.busy never leaks.
// Without a window outside startup, as in tests, it drops fn.
func (a *app) post(fn func()) {
	if fn == nil {
		return
	}
	postMu.Lock()
	win := a.win
	if win == nil {
		if a.booting {
			a.pendingPost = append(a.pendingPost, fn)
		}
		postMu.Unlock()
		return
	}
	postMu.Unlock()
	win.Update(func() {
		fn()
		a.syncThumbs()
		a.redraw()
	})
}

func (a *app) flushPendingPosts(win *mygo.Window) {
	postMu.Lock()
	a.win = win
	a.booting = false
	pending := a.pendingPost
	a.pendingPost = nil
	postMu.Unlock()
	if len(pending) > 0 && win != nil {
		win.Update(func() {
			for _, fn := range pending {
				fn()
			}
			a.syncThumbs()
			a.redraw()
		})
	}
}

// postQuiet returns a post that runs fn on the main thread but redraws
// only if shown, asked there, says what fn changed is on screen: progress
// every tenth of a second that nothing shows wakes no window.
func (a *app) postQuiet(shown func() bool) func(func()) {
	return func(fn func()) {
		if a.win == nil {
			return
		}
		mygo.RunOnMain(func() {
			fn()
			if shown() {
				a.redraw()
			}
		})
	}
}

func (a *app) mainWindowSuspended() bool {
	return a.mainHidden || a.mainOccluded
}

func (a *app) startOcclusionWatch() {
	a.stopOcclusionWatch()
	if a.win == nil || a.mainHidden {
		return
	}
	stop := make(chan struct{})
	a.occStop = stop
	go func() {
		// Check quickly once blurred so background video stops right away, then poll at 500ms.
		timer := time.NewTimer(150 * time.Millisecond)
		defer timer.Stop()
		for {
			select {
			case <-stop:
				return
			case <-timer.C:
				mygo.RunOnMain(func() {
					if a.occStop != stop || a.win == nil || a.mainHidden {
						return
					}
					occ := windowFullyOccluded(a.win.NativeHandle())
					if occ == a.mainOccluded {
						return
					}
					a.mainOccluded = occ
					if gpuTraceBuild != "" {
						traceNote("window occluded=%t", occ)
					}
					if a.pluginBackdrops != nil {
						a.pluginBackdrops.setHidden(occ)
					}
					if occ {
						a.mainDirty = true
						player.SetAnalyzing(false)
						// Rebuild once to retire previously armed animations.
						a.win.Invalidate()
					} else {
						a.mainDirty = false
						a.win.Invalidate()
					}
				})
				timer.Reset(500 * time.Millisecond)
			}
		}
	}()
}

func (a *app) stopOcclusionWatch() {
	if a.occStop != nil {
		close(a.occStop)
		a.occStop = nil
	}
}

func (a *app) scheduleBlurBackdropPause() {
	a.cancelBlurBackdropPause()
	if !a.settings.pauseBackdropOnBlur() || a.win == nil || a.mainHidden || a.pluginBackdrops == nil {
		return
	}
	var timer *time.Timer
	timer = time.AfterFunc(2*time.Second, func() {
		mygo.RunOnMain(func() {
			if a.blurBackdropTimer != timer || !a.settings.pauseBackdropOnBlur() || a.win == nil || a.mainHidden || a.win.IsFocused() {
				return
			}
			a.blurBackdropTimer = nil
			if a.pluginBackdrops != nil {
				a.pluginBackdrops.setBlurPaused(true)
				if !a.mainOccluded {
					a.win.Invalidate()
				}
			}
		})
	})
	a.blurBackdropTimer = timer
}

func (a *app) setPauseBackdropOnBlur(on bool) {
	if gpuTraceBuild != "" {
		traceNote("wallpaper pauseOnBlur=%t", on)
	}
	setBoolPtr(&a.settings.PauseBackdropOnBlur, on)
	if on && a.win != nil && !a.win.IsFocused() {
		a.scheduleBlurBackdropPause()
	} else if a.cancelBlurBackdropPause() {
		a.redraw()
	}
}

func (a *app) cancelBlurBackdropPause() bool {
	if a.blurBackdropTimer != nil {
		a.blurBackdropTimer.Stop()
		a.blurBackdropTimer = nil
	}
	if a.pluginBackdrops == nil {
		return false
	}
	was := a.pluginBackdrops.blurPaused.Load()
	a.pluginBackdrops.setBlurPaused(false)
	return was
}

func (a *app) redraw() {
	if a.trayPopup != nil {
		a.trayPopup.Invalidate()
	}
	if a.mainWindowSuspended() {
		a.mainDirty = true
	} else if a.win != nil {
		a.win.Invalidate()
	}
	if a.notch != nil && a.notch.win != nil {
		a.notch.win.Invalidate()
	}
	if a.deskWin != nil {
		a.deskWin.Invalidate()
	}
	if a.taskbar.win != nil {
		a.taskbar.win.Invalidate()
	}
	if a.miniWin != nil {
		a.miniWin.Invalidate()
	}
	if a.more.miniMore.win != nil {
		// Its queue lights the song playing.
		a.more.miniMore.win.Invalidate()
	}
}

// shotHook, when set, drives the app to check its design.
var shotHook func(a *app)

func (a *app) showMain() {
	if automationQuiet() {
		// The AI's press, which leaves the window where it is.
		return
	}
	if a.win != nil {
		if a.win.IsMinimized() {
			a.win.Restore()
		}
		a.win.Show()
		a.win.Focus()
		// From the menu bar alone the app may be inactive.
		mygo.App.Focus()
	}
}

// Run runs the app until it quits.
func Run() error {
	if err := prepareProfile(); err != nil {
		return err
	}
	a := &app{
		playlists:  map[music.Ref]*music.Playlist{},
		loadingPl:  map[music.Ref]bool{},
		plErr:      map[music.Ref]string{},
		artists:    map[music.Ref]*artistData{},
		albums:     map[music.Ref]*albumData{},
		users:      map[music.Ref]*userData{},
		podcasts:   map[music.Ref]*podcastData{},
		podcastTab: &podcastTab{},
		searches:   map[route]*searchData{},
		lyricAt:    -1,
		queueAt:    -1,
		cacheUsed:  -1,
		otherUsed:  -1,
	}
	// One Cloudy at a time: launched again, it shows the window of the one
	// running, from the tray too, and goes. An update starts the new
	// version after the old one let go of the lock.
	if !mygo.App.RequestSingleInstanceLock() {
		return nil
	}
	mygo.App.OnSecondInstance(func(args []string, _ string) {
		diag.Note("display: existing-instance kept active=%t requestedCompat=%t restartRequired=true", a.settings.displayCompatActive, hasArg(args, "--display-compat"))
		// Started out of sight (the MCP server, in the background): the
		// window stays where it is.
		if !hasArg(args, "--hidden") {
			a.showMain()
		}
		for _, arg := range args {
			a.pluginLink(arg)
		}
	})
	a.listenForOpenedFiles()
	mygo.App.OnOpenURL(a.pluginLink)
	if shouldMigrateFormerProfile() {
		moveOldData()
		copyFormerData()
	}
	// After the lock, and in the data directory where it stays.
	mygo.App.SetVersion(appMultiVersion)
	startCrashLog()
	mygo.App.SetLanguages(appLanguage)
	// An isolated profile too, where only its own copy would update and
	// only when asked (UpdateChecks is off below).
	a.useUpdater()
	ready := make(chan struct{})
	diag.Start(mygo.App.Version())
	stopTrace := startGPUTrace()
	defer stopTrace()
	go func() {
		migrateRecords()
		close(ready)
	}()
	mygo.App.WhenReady(func() {
		postMu.Lock()
		a.booting = true
		postMu.Unlock()
		a.startupCache.bootStart = time.Now()
		a.settings = loadSettings()
		if runtime.GOOS == "windows" {
			reason := a.settings.startDisplay(os.Args[1:])
			if a.settings.displayCompatActive {
				ui.EnableD3DCompatibility()
			}
			if reason == "spoofed-gpu-prompt" && !isolatedProfile {
				a.displayGuideOpen = true
			}
			a.beginDisplayLog(reason)
		}
		diag.Note("startup: settings loaded in %dms", time.Since(a.startupCache.bootStart).Milliseconds())
		if isolatedProfile {
			a.settings.GlobalKeys = false
			a.settings.UpdateChecks = false
			a.settings.Volume = isolatedVolume()
		}
		if !isolatedProfile && a.settings.isFreshInstall && !a.settings.OnboardingDone {
			a.onboardingOpen = true
			if a.settings.displayAutoDetail != "" {
				a.onboardingStep = 1
			} else {
				a.onboardingStep = 0
			}
			a.displayGuideOpen = false
		}
		a.sideFold()
		ui.SetIgnoreReduceMotion(a.settings.IgnoreSystemMotion)
		a.applyUpdateSource()
		a.applyUpdateChannel()
		a.applyOutput()
		a.settings.applyAppearance()
		a.loadFont()
		a.npPane = a.lyricsPaneChosen()
		// Before the window: on Windows it lays out its content as it is
		// made, and the view asks the player what plays.
		a.art = newArtCache(a.post)
		if dir := otherCacheDir(a.settings.CacheFolder); dir != "" {
			a.art.disk = newArtDisk(dir, cacheLimitBytes(a.settings.OtherCacheMB))
		}
		a.initQQSource()
		a.loadStartupSnapshot()
		a.pl = player.New(a.post)
		a.multiMedia = &fallbackMedia{app: a}
		a.pl.Media = a.multiMedia
		a.pl.ForPlayback = plugin.ForPlayback
		a.pl.PluginCover = pluginCover
		a.pl.PodcastSpeed = a.settings.PodcastSpeed
		a.pl.SetEffects(a.currentEffects(), false)
		a.pl.Quality = a.rawQualityPrefFor
		a.pl.MaxLoadRetries = 2
		a.useMoreWords()
		a.useOwnLyrics()
		a.useMediaCover(false)
		a.pl.Normalize = func() bool { return a.settings.Normalize }
		a.pl.Crossfade = a.togetherCrossfade
		a.pl.Smart = a.togetherSmart
		a.pl.BuildUp = func() bool { return a.settings.BuildUp }
		a.useAutomix()
		a.pl.Cache = newSongCache(a.settings.CacheFolder, a.settings.CacheMB)
		a.pl.Loud = openLoudness()
		a.pl.Curves = openCurves()
		// 换景 sets each part of a song by how loud it is.
		a.pl.WantCurve = func() bool { return a.settings.StageStyle == "scene" }
		go player.DropStreamSpools()
		a.pl.LocalFile = a.localFileFor
		a.noteDownloadsAtStart()
		a.pl.Listened = func(m music.Track, played time.Duration, ended bool) {
			told := a.listened(m, played, ended)
			a.keepListened(m, played, ended, told, time.Now())
			a.remember(m, played, ended)
			if ended {
				a.together.natural = true
			}
		}
		a.pl.Leaving = a.noteSpot
		a.pl.SongStopped = func() {
			a.sleep.minutes = 0
			a.toast = "定时结束，本首播完后已暂停"
		}
		a.startPresence()
		a.pl.Changed = func() {
			a.syncPlaybackAwake()
			a.keepSession()
			a.noteQueueSource()
			a.followResume()
			a.autoFollow()
			a.syncCaptions()
			a.syncThumbs()
			a.syncPresence()
			a.togetherNoteLocal()
			a.scrobbleStarted()
			a.preloadNextRoute()
			// 暂停后的桌面歌词已停止定时刷新，恢复播放时需唤醒其他窗口。
			a.redraw()
		}
		a.volume = a.settings.Volume
		a.pl.SetVolume(a.volume)
		a.windowMaterial = a.settings.mainWindowMaterial()
		startHidden := a.startsHidden()
		a.art.setHidden(startHidden)
		win := mygo.NewWindow(mygo.WindowOptions{
			Title:         mygo.App.Name(),
			Width:         1180,
			Height:        780,
			MinWidth:      880,
			MinHeight:     580,
			StateKey:      "main",
			TitleBarStyle: mygo.TitleBarHidden,
			// As tall as the edge over a page (Linux, Windows).
			TitleBarHeight: buttonsHeight,
			// Inset from the corner, within the sidebar, as macOS 26's
			// apps with a sidebar place them.
			TrafficLightPosition: &mygo.Point{X: 20, Y: 20},
			Vibrancy:             a.windowMaterial,
			BackgroundColor:      "light-dark(#ffffff, #141416)",
			Content:              ui.View(a.view),
			// Started at login, as the listener asked: to the tray.
			Hidden: startHidden,
		})
		a.flushPendingPosts(win)
		atomic.StoreUintptr(&a.hostHWND, win.NativeHandle())
		a.ensurePluginBackdrops()
		diag.Note("startup: window created in %dms", time.Since(a.startupCache.bootStart).Milliseconds())
		a.setMenu()
		if isolatedProfile {
			quitWithParent()
		}
		a.startPlugins()
		a.syncAutomation()
		a.applyGlobalKeys()
		a.watchAltTab()
		if gpuTraceBuild != "" {
			a.win.OnMaximize(func() { a.noteDisplay("maximize") })
			a.win.OnUnmaximize(func() { a.noteDisplay("unmaximize") })
		}
		// The notch player is macOS's, over its menu bar: elsewhere it would
		// hang at the top of the screen as a black box.
		if runtime.GOOS == "darwin" {
			a.notch = newNotch(a)
		}
		a.win.OnShow(func() {
			a.noteDisplay("show")
			a.mainHidden = false
			a.mainOccluded = false
			a.stopOcclusionWatch()
			wasBlurPaused := a.cancelBlurBackdropPause()
			a.cancelMinimizeDeepRelease()
			a.mem.setBackgrounded(false)
			a.art.setHidden(false)
			if a.pluginBackdrops != nil {
				a.pluginBackdrops.setHidden(false)
			}
			if a.mainDirty || wasBlurPaused {
				a.mainDirty = false
				a.win.Invalidate()
			}
			a.syncDock()
		})
		a.win.OnHide(func() {
			a.noteDisplay("hide")
			a.mainDirty = true
			a.mainHidden = true
			a.mainOccluded = false
			a.stopOcclusionWatch()
			a.cancelBlurBackdropPause()
			a.cancelMinimizeDeepRelease()
			a.mem.setBackgrounded(true)
			player.SetAnalyzing(false)
			if a.pluginBackdrops != nil {
				a.pluginBackdrops.setHidden(true)
			}
			a.syncDock()
			a.privateWindowPaused()
			a.releaseHidden(true)
		})
		// Shown or switched to the morning after, it shows the new day's.
		a.win.OnFocus(func() {
			a.noteDisplay("focus")
			a.mainHidden = false
			a.mainOccluded = false
			a.stopOcclusionWatch()
			wasBlurPaused := a.cancelBlurBackdropPause()
			a.cancelMinimizeDeepRelease()
			a.mem.setBackgrounded(false)
			a.art.setHidden(false)
			if a.pluginBackdrops != nil {
				a.pluginBackdrops.setHidden(false)
			}
			if a.mainDirty || wasBlurPaused {
				a.mainDirty = false
				a.win.Invalidate()
			}
			a.freshenPersonal()
			a.syncListening(false)
			a.recheckQueue(false)
			a.privateWindowFocused(time.Now())
		})
		a.win.OnBlur(func() {
			a.noteDisplay("blur")
			a.privateWindowBlur(time.Now())
			a.scheduleBlurBackdropPause()
			a.startOcclusionWatch()
			a.releaseAfter(blurDelay, eventWorth)
		})
		a.win.OnMinimize(func() {
			a.noteDisplay("minimize")
			a.mainDirty = true
			a.mainHidden = true
			a.mainOccluded = false
			a.stopOcclusionWatch()
			a.cancelBlurBackdropPause()
			a.mem.setBackgrounded(true)
			player.SetAnalyzing(false)
			if a.pluginBackdrops != nil {
				a.pluginBackdrops.setHidden(true)
			}
			a.privateWindowPaused()
			a.releaseHidden(false)
			a.scheduleMinimizeDeepRelease()
		})
		a.win.OnRestore(func() {
			a.noteDisplay("restore")
			a.mainHidden = false
			a.mainOccluded = false
			a.stopOcclusionWatch()
			wasBlurPaused := a.cancelBlurBackdropPause()
			a.cancelMinimizeDeepRelease()
			a.mem.setBackgrounded(false)
			a.art.setHidden(false)
			if a.pluginBackdrops != nil {
				a.pluginBackdrops.setHidden(false)
			}
			if a.mainDirty || wasBlurPaused {
				a.mainDirty = false
				a.win.Invalidate()
			}
			a.privateWindowRestored(time.Now())
		})
		a.listenForDrops()
		a.watchQuiet()
		a.startUIWatchdog()
		a.warmShaders()
		a.loadLibraryLater()
		a.scanDownloadsSoon()
		a.applyTray()
		a.syncDock()
		a.applyDeskLyrics()
		a.applyTaskbarLyrics()
		mygo.Screen.OnDisplaysChanged(func() {
			a.post(func() {
				a.noteDisplay("monitors-changed")
				a.refitFloats()
			})
		})
		// The thumbnail's buttons, and their glyphs as the taskbar turns
		// light or dark.
		a.readTaskbarDark()
		a.readSysAccent()
		mygo.Theme.OnUpdated(func() {
			a.post(func() {
				a.readTaskbarDark()
				a.readSysAccent()
			})
		})
		// A version that came out since the app last ran shows soon after
		// it opens, and one a day after that, if the listener asks for it.
		a.noteVersion(mygo.App.Version())
		// A window restored in full screen (by a run that ended in it) is
		// known to be, so that F11 takes it out.
		a.npFull = a.win.IsFullScreen()
		go a.autoCheckUpdates()
		go a.autoUpdateLXSources()
		if shotHook != nil {
			shotHook(a)
		}
		// Closing the window hides it: music plays on, and the Dock icon
		// or the tray's brings it back. A Linux desktop without a tray
		// has neither, so there closing it quits, as it does wherever the
		// listener asked for that (settings.CloseQuits).
		a.win.OnClose(func(e *mygo.CloseEvent) {
			if a.quitting {
				return
			}
			e.PreventDefault()
			a.closePrivateMessages()
			if !a.settings.CloseQuits && (runtime.GOOS == "darwin" || a.tray != nil) {
				a.hideMain()
			} else {
				mygo.App.Quit()
			}
		})
	})
	a.followProgress()
	keep := func() {
		a.settings.Volume = a.volume
		a.settings.save()
		a.saveSession()
		if write := a.transcriptWrite(); write != nil {
			write()
		}
	}
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
		a.noteDisplay("quit")
		a.stopUIWatchdog()
		a.stopAutomation()
		a.closeSongRecognition()
		a.closePrivateMessages()
		// Out of full screen before the window's state is kept, or the
		// next run opens in it.
		a.setNpFull(false)
		a.quitting = true
		a.syncPlaybackAwake()
		keep()
	})
	// Windows ending the session (shutting down, signing out) ends the app
	// without a quit: what was kept would be lost, the volume back at 80%
	// at every start (a viewer, 1.3.2).
	mygo.App.OnQuit(func() {
		if !a.quitting {
			a.closeSongRecognition()
			a.closePrivateMessages()
			a.quitting = true
			a.syncPlaybackAwake()
			keep()
		}
	})
	// Windows leaves an icon in the notification area after its app until
	// the pointer passes over it.
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) {
		a.stopUIWatchdog()
		a.stopOcclusionWatch()
		a.cancelBlurBackdropPause()
		a.plugins.close()
		a.stopV12Plugins()
		a.stopTaskbarLyrics()
		a.closeTrayPopup()
		if a.tray != nil {
			a.tray.Destroy()
		}
	})
	mygo.App.OnWindowAllClosed(func() {})
	mygo.App.OnActivate(func(bool) { a.showMain() })
	// Finish selecting the record paths before starting the event loop.
	<-ready
	return mygo.App.Run()
}
