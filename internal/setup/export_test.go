// SPDX-License-Identifier: GPL-3.0-or-later

package setup

// The guided texts for the external tests, by 04 id (guided_test.go asserts the run's stderr
// against them), and wrap, which a table text is printed through.
var Texts = map[string]string{
	"S0.intro":         textIntro,
	"S0.stopped":       textStopped,
	"S0.failed":        textFailed,
	"S0.number":        textNumber,
	"S0.number-r":      textNumberR,
	"S0.yesno":         textYesNo,
	"S1.ask":           textRootAsk,
	"S1.temp":          textTemp,
	"S1.gittree":       textGitTree,
	"S1.root":          textRoot,
	"S1.repo":          textRepoAsk,
	"S1.repo-secret":   textRepoSecret,
	"S1.key":           textKeyAbout,
	"S2.ask":           textAppAsk,
	"S2.question":      textAppQuestion,
	"S2.create":        textAppCreate,
	"S3.about":         textTokenAbout,
	"S3.where":         textTokenWhere,
	"S3.again":         textTokenAgain,
	"S3.shape":         textTokenShape,
	"S3.refused":       textTokenRefused,
	"S3.offline":       textTokenOffline,
	"S3.ok":            textTokenOK,
	"S3.stored":        textTokenStored,
	"S3.stale":         textTokenStale,
	"5d":               textRoleWho,
	"S4.none":          textNoneHead,
	"S4.none-perms":    textNonePerms,
	"S4.pick":          textPickGuildHead,
	"S5.what":          textChannelsWhat,
	"S5.makes":         textChannelsMakes,
	"S5.picks":         textChannelsPicks,
	"S5.lobby":         textPickLobby,
	"S5.notice":        textPickNotice,
	"S5.sessions":      textPickSessions,
	"S5.ended":         textPickEnded,
	"S5.ended-same":    textPickEndedSame,
	"S5.notice-same":   textPickNoticeSame,
	"S1.tilde":         textTilde,
	"S1.home":          textHome,
	"role-later":       textRoleAskLater,
	"S5.perms":         textPickPerms,
	"S5.cannot":        textCannotUse,
	"S5.hold":          textRoleHold,
	"S5.head-channels": textHeadChannels,
	"S5.head-roles":    textHeadRoles,
	"S1.token":         textPushToken,
	"S1.repo-ok-p":     textRepoOKPractice,
	"S1.repo-ok-p2":    textRepoOKPracticeNext,
	"S8.ok":            textCheckOK,
	"title":            textTitle,
	"S6.what":          textEngineWhat,
	"S6.missing":       textEngineMissing,
	"S6.found":         textEngineFound,
	"S6.refused":       textEngineRefused,
	"S6.shim":          textEngineShim,
	"S6.version":       textEngineVersion,
	"S6.login":         textEngineLogin,
	"S6.missing-given": textEngineMissingGiven,
	"reason-absent":    textReasonAbsent,
	"reason-not-exe":   textReasonNotExe,
	"reason-version":   textReasonVersion,
	"S9.live":          textStartLive,
	"S9.commands":      textStartCommands,
	"S9.background":    textStartBackground,
	"S9.held":          textStartHeld,
	"S9.task":          textStartTask,
	"S9.task-runs":     textStartTaskRuns,
	"S9.failed":        textStartFailed,
	"S9.job":           textStartJob,
	// Step 12, the sign-in (login.go).
	"S10.ask":               textLoginAsk,
	"S10.ask-question":      textLoginAskQuestion,
	"S10.register-head":     textRegisterHead,
	"S10.register":          textRegister,
	"S10.register-prompt":   textRegisterPrompt,
	"S10.credential":        textCredential,
	"S10.credential-prompt": textCredentialPrompt,
	"S10.signin":            textSignin,
	"S10.code":              textCode,
	"S10.done":              textLoginDone,
	"S10.later":             textLoginLater,
	"S10.noreg":             textNoReg,
	"S10.one":               textOne,
	"S10.who-head":          textWhoHead,
	"S10.who-prompt":        textWhoPrompt,
	"S10.nocred":            textNoCred,
	"S10.which-head":        textWhichHead,
	"S10.which-prompt":      textWhichPrompt,
	"S10.signedin":          textSignedIn,
	"S10.failed":            textSignInFailed,
	"S10.default":           textDefault,
	"S10.default-kept":      textDefaultKept,
	"S10.kept":              textKept,
	"S10.kept-question":     textKeptQuestion,
	"S10.refused":           textLoginRefused,
	"S10.gone":              textLoginGone,
	"S10.server-unknown":    textServerUnknown,
	"S10.failed-exit":       textSignInExit,
	"S10.failed-status":     textSignInStatus,
}

// SetOwnsDir replaces the sign-in's ownership check until restore.
func SetOwnsDir(f func(dir string) (bool, error)) (restore func()) {
	old := ownsDir
	ownsDir = f
	return func() { ownsDir = old }
}

// InstallPage is S6.missing's install page.
const InstallPage = installPage

// Wrap is wrap.
var Wrap = wrap

// The boot start's texts (boot.go), by 04 id.
var BootTexts = map[string]string{
	"S11.ask":          textBootAsk,
	"S11.question":     textBootQuestion,
	"S11.on":           textBootOn,
	"S11.on-commands":  textBootOnCommands,
	"S11.on-update":    textBootOnUpdate,
	"S11.refused":      textBootRefused,
	"S11.refused-line": textBootRefusedLine,
	"S11.linger":       textBootLinger,
	"S11.linger-line":  textBootLingerLine,
	"S11.uac":          textBootUAC,
	"S11.space":        textBootSpace,
	"S11.sudo":         textBootSudo,
	"S11.refreshed":    textBootRefreshed,
	"S11.nouser":       textBootNoUser,
	"S11.none":         textBootNone,
	"S11.other":        textBootOther,
	"S11.failed":       textBootFailed,
	"S11.notrunning":   textBootNotRunning,
	"S11.handover":     textBootHandover,
	"S11.removed":      textBootRemoved,
	"what-task":        textBootWhatTask,
	"what-systemd":     textBootWhatSystemd,
	"what-cron":        textBootWhatCron,
}

// The boot start's pure definitions.
var (
	TaskXML     = taskXML
	SystemdUnit = systemdUnit
	CronLine    = cronLine
	CronEdit    = cronEdit
	UTF16File   = utf16File
	PersonSID   = personSID
)

// SetBootRename replaces the copy's rename until restore.
func SetBootRename(f func(from, to string) error) (restore func()) {
	old := bootRename
	bootRename = f
	return func() { bootRename = old }
}

// SetExecutable replaces the binary's path HostCommand prints until restore.
func SetExecutable(f func() (string, error)) (restore func()) {
	old := executable
	executable = f
	return func() { executable = old }
}
