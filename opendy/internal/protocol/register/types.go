package register

const (
	DefaultRegisterOrigin = "https://log.snssdk.com"
	RegisterPath          = "/service/2/device_register/"
	AppID                 = "1128"
	AppName               = "aweme"
	PackageName           = "com.ss.android.ugc.aweme"
	VersionName           = "41.7.0"
	VersionCode           = "410700"
	ManifestVersionCode   = "410701"
	UpdateVersionCode     = "41070100"
)

type Response struct {
	DeviceID    string
	InstallID   string
	DeviceToken string
	KlinkEGDI   string
	ServerTime  int64
	NewUser     int
}
