package ask

import (
	"regexp"
	"strings"
)

// GuideAction is the small fixed list of actions the browser is allowed to run.
// The AI never sends JavaScript, CSS selectors, or arbitrary URLs.
const (
	ActionNavigate = "navigate"
	ActionPoint    = "point"
	ActionClick    = "click"
	ActionType     = "type"
	ActionSelect   = "select"
	ActionWaitUser = "wait_user"
	ActionExplain  = "explain"
)

// Guide modes.
const (
	ModeAsk  = "ask"
	ModeShow = "show"
	ModeDo   = "do"
)

// ControlSpec describes one registered control on Signing.co.za.
// Serious and Sensitive are hard-coded here (and mirrored in ask.js);
// the AI can never override them.
type ControlSpec struct {
	ID        string
	Page      string
	Kind      string   // button, link, input, select, textarea, checkbox, tab, region
	Serious   bool     // Both Show and Do modes stop and let the person press it themselves.
	Sensitive bool     // Do mode never reads or fills it; Show mode may point at it without reading its value.
	Roles     []string // empty or ["any"] means any role; ["signed_out"] or specific roles like ["Admin","Manager"]
}

// ControlState is the minimal state of a visible registered control sent by the browser.
// Never includes field values, document text, or account details.
type ControlState struct {
	ID    string `json:"id"`
	State string `json:"state"` // visible, disabled, empty, filled
}

// GuideStep is one checked step sent to the browser.
type GuideStep struct {
	Action    string `json:"action"`
	Control   string `json:"control,omitempty"`
	Route     string `json:"route,omitempty"`
	Tab       string `json:"tab,omitempty"`
	Value     string `json:"value,omitempty"`
	LocalSlot string `json:"local_slot,omitempty"` // optional client-side slot ("email" or "phone") filled locally without sending to Gemini
	Note      string `json:"note"`
	Example   string `json:"example,omitempty"` // made-up example, clearly shown as an example
	Serious   bool   `json:"serious,omitempty"`
	Sensitive bool   `json:"sensitive,omitempty"`
}

// GuidePlan is the validated plan returned with an answer.
type GuidePlan struct {
	Recipe string      `json:"recipe"`
	Title  string      `json:"title"`
	Mode   string      `json:"mode"` // ask, show, do
	Steps  []GuideStep `json:"steps"`
}

// ModelGuide is the structured guide selection returned by Gemini.
type ModelGuide struct {
	Recipe string            `json:"recipe"`
	Mode   string            `json:"mode"`
	Params map[string]string `json:"params,omitempty"`
}

// ControlRegistry is the single source of truth on the server for every
// registered control on Signing.co.za.
var ControlRegistry = map[string]ControlSpec{
	// Navigation
	"nav.dashboard":    {ID: "nav.dashboard", Page: "any", Kind: "link"},
	"nav.new_business": {ID: "nav.new_business", Page: "any", Kind: "link"},
	"nav.profile":      {ID: "nav.profile", Page: "any", Kind: "link"},
	"nav.security":     {ID: "nav.security", Page: "any", Kind: "link"},
	"nav.sessions":     {ID: "nav.sessions", Page: "any", Kind: "link"},
	"nav.login":        {ID: "nav.login", Page: "public", Kind: "link"},
	"nav.signup":       {ID: "nav.signup", Page: "public", Kind: "link"},

	// Sign up (/signup)
	"signup.invite":        {ID: "signup.invite", Page: "signup", Kind: "input", Roles: []string{"signed_out"}},
	"signup.invite_submit": {ID: "signup.invite_submit", Page: "signup", Kind: "button", Roles: []string{"signed_out"}},
	"signup.name":          {ID: "signup.name", Page: "signup", Kind: "input", Roles: []string{"signed_out"}},
	"signup.email":         {ID: "signup.email", Page: "signup", Kind: "input", Roles: []string{"signed_out"}},
	"signup.country":       {ID: "signup.country", Page: "signup", Kind: "select", Roles: []string{"signed_out"}},
	"signup.phone":         {ID: "signup.phone", Page: "signup", Kind: "input", Roles: []string{"signed_out"}},
	"signup.password":      {ID: "signup.password", Page: "signup", Kind: "input", Sensitive: true, Roles: []string{"signed_out"}},
	"signup.submit":        {ID: "signup.submit", Page: "signup", Kind: "button", Serious: true, Roles: []string{"signed_out"}},
	"signup.email_code":    {ID: "signup.email_code", Page: "signup", Kind: "input", Sensitive: true, Roles: []string{"signed_out"}},
	"signup.wa_code":       {ID: "signup.wa_code", Page: "signup", Kind: "input", Sensitive: true, Roles: []string{"signed_out"}},

	// Sign in (/login)
	"login.email":    {ID: "login.email", Page: "login", Kind: "input", Roles: []string{"signed_out"}},
	"login.password": {ID: "login.password", Page: "login", Kind: "input", Sensitive: true, Roles: []string{"signed_out"}},
	"login.submit":   {ID: "login.submit", Page: "login", Kind: "button", Serious: true, Roles: []string{"signed_out"}},
	"login.magic":    {ID: "login.magic", Page: "login", Kind: "button", Serious: true, Roles: []string{"signed_out"}},
	"login.totp":     {ID: "login.totp", Page: "login", Kind: "input", Sensitive: true, Roles: []string{"signed_out"}},

	// Dashboard (/app)
	"dash.new_business":  {ID: "dash.new_business", Page: "dashboard", Kind: "link"},
	"dash.open_business": {ID: "dash.open_business", Page: "dashboard", Kind: "link"},

	// Create business (/app/businesses/new)
	"biz.name":   {ID: "biz.name", Page: "business_new", Kind: "input"},
	"biz.title":  {ID: "biz.title", Page: "business_new", Kind: "input"},
	"biz.submit": {ID: "biz.submit", Page: "business_new", Kind: "button"},

	// Profile (/app/profile)
	"profile.name_edit":  {ID: "profile.name_edit", Page: "profile", Kind: "button"},
	"profile.name_input": {ID: "profile.name_input", Page: "profile", Kind: "input"},
	"profile.name_save":  {ID: "profile.name_save", Page: "profile", Kind: "button"},

	// Security (/app/security)
	"sec.2fa_start":          {ID: "sec.2fa_start", Page: "security", Kind: "button", Serious: true},
	"sec.2fa_code":           {ID: "sec.2fa_code", Page: "security", Kind: "input", Sensitive: true},
	"sec.2fa_confirm":        {ID: "sec.2fa_confirm", Page: "security", Kind: "button", Serious: true},
	"sec.2fa_disable_open":   {ID: "sec.2fa_disable_open", Page: "security", Kind: "button", Serious: true},
	"sec.2fa_disable_code":   {ID: "sec.2fa_disable_code", Page: "security", Kind: "input", Sensitive: true},
	"sec.2fa_disable_submit": {ID: "sec.2fa_disable_submit", Page: "security", Kind: "button", Serious: true},
	"pw.current":             {ID: "pw.current", Page: "security", Kind: "input", Sensitive: true},
	"pw.code":                {ID: "pw.code", Page: "security", Kind: "input", Sensitive: true},
	"pw.new":                 {ID: "pw.new", Page: "security", Kind: "input", Sensitive: true},
	"pw.confirm":             {ID: "pw.confirm", Page: "security", Kind: "input", Sensitive: true},
	"pw.submit":              {ID: "pw.submit", Page: "security", Kind: "button", Serious: true},
	"acct.disable_open":      {ID: "acct.disable_open", Page: "security", Kind: "button", Serious: true},
	"acct.disable_submit":    {ID: "acct.disable_submit", Page: "security", Kind: "button", Serious: true},

	// Sessions (/app/sessions)
	"sess.list":       {ID: "sess.list", Page: "sessions", Kind: "region"},
	"sess.revoke_all": {ID: "sess.revoke_all", Page: "sessions", Kind: "button", Serious: true},

	// Workspace tabs (/app/b/:id)
	"ws.tab.docs":      {ID: "ws.tab.docs", Page: "workspace", Kind: "tab"},
	"ws.tab.templates": {ID: "ws.tab.templates", Page: "workspace", Kind: "tab", Roles: []string{"Admin", "Manager"}},
	"ws.tab.team":      {ID: "ws.tab.team", Page: "workspace", Kind: "tab", Roles: []string{"Admin", "Manager"}},
	"ws.tab.specimen":  {ID: "ws.tab.specimen", Page: "workspace", Kind: "tab"},
	"ws.tab.matcher":   {ID: "ws.tab.matcher", Page: "workspace", Kind: "tab", Roles: []string{"Admin", "Manager", "Filer"}},
	"ws.tab.settings":  {ID: "ws.tab.settings", Page: "workspace", Kind: "tab", Roles: []string{"Admin"}},
	"ws.tab.keys":      {ID: "ws.tab.keys", Page: "workspace", Kind: "tab", Roles: []string{"Admin"}},
	"ws.tab.trash":     {ID: "ws.tab.trash", Page: "workspace", Kind: "tab", Roles: []string{"Admin", "Manager"}},

	// Packages panel
	"pkg.name":         {ID: "pkg.name", Page: "workspace", Kind: "input", Roles: []string{"Admin", "Manager", "Filer"}},
	"pkg.templates":    {ID: "pkg.templates", Page: "workspace", Kind: "region", Roles: []string{"Admin", "Manager", "Filer"}},
	"pkg.expiry":       {ID: "pkg.expiry", Page: "workspace", Kind: "input", Roles: []string{"Admin", "Manager", "Filer"}},
	"pkg.draft_submit": {ID: "pkg.draft_submit", Page: "workspace", Kind: "button", Roles: []string{"Admin", "Manager", "Filer"}},
	"pkg.list":         {ID: "pkg.list", Page: "workspace", Kind: "region"},
	"pkg.send":         {ID: "pkg.send", Page: "workspace", Kind: "button", Serious: true, Roles: []string{"Admin", "Manager", "Filer"}},

	// Package detail (/app/b/:id/packages/:pid)
	"pkg.countersign": {ID: "pkg.countersign", Page: "package_detail", Kind: "button", Serious: true},
	"pkg.decline":     {ID: "pkg.decline", Page: "package_detail", Kind: "button", Serious: true},

	// Templates panel
	"tpl.new":            {ID: "tpl.new", Page: "workspace", Kind: "button", Roles: []string{"Admin", "Manager"}},
	"tpl.list":           {ID: "tpl.list", Page: "workspace", Kind: "region", Roles: []string{"Admin", "Manager"}},
	"tpl.name":           {ID: "tpl.name", Page: "workspace", Kind: "input", Roles: []string{"Admin", "Manager"}},
	"tpl.view_titles":    {ID: "tpl.view_titles", Page: "workspace", Kind: "input", Roles: []string{"Admin", "Manager"}},
	"tpl.sign_titles":    {ID: "tpl.sign_titles", Page: "workspace", Kind: "input", Roles: []string{"Admin", "Manager"}},
	"tpl.editor":         {ID: "tpl.editor", Page: "workspace", Kind: "region", Roles: []string{"Admin", "Manager"}},
	"tpl.save":           {ID: "tpl.save", Page: "workspace", Kind: "button", Roles: []string{"Admin", "Manager"}},
	"tpl.save_existing":  {ID: "tpl.save_existing", Page: "workspace", Kind: "button", Serious: true, Roles: []string{"Admin", "Manager"}},
	"tpl.preview_toggle": {ID: "tpl.preview_toggle", Page: "workspace", Kind: "button", Serious: true, Roles: []string{"Admin", "Manager"}},

	// Team panel
	"team.inv_name":   {ID: "team.inv_name", Page: "workspace", Kind: "input", Roles: []string{"Admin", "Manager"}},
	"team.inv_email":  {ID: "team.inv_email", Page: "workspace", Kind: "input", Roles: []string{"Admin", "Manager"}},
	"team.inv_title":  {ID: "team.inv_title", Page: "workspace", Kind: "input", Roles: []string{"Admin", "Manager"}},
	"team.inv_role":   {ID: "team.inv_role", Page: "workspace", Kind: "select", Roles: []string{"Admin", "Manager"}},
	"team.inv_submit": {ID: "team.inv_submit", Page: "workspace", Kind: "button", Serious: true, Roles: []string{"Admin", "Manager"}},
	"team.list":       {ID: "team.list", Page: "workspace", Kind: "region", Roles: []string{"Admin", "Manager"}},

	// Specimen panel
	"spec.area": {ID: "spec.area", Page: "workspace", Kind: "region", Sensitive: true, Serious: true},

	// API keys panel
	"keys.name":          {ID: "keys.name", Page: "workspace", Kind: "input", Roles: []string{"Admin"}},
	"keys.create_submit": {ID: "keys.create_submit", Page: "workspace", Kind: "button", Serious: true, Roles: []string{"Admin"}},
	"keys.list":          {ID: "keys.list", Page: "workspace", Kind: "region", Roles: []string{"Admin"}},

	// Settings panel
	"settings.require_2fa": {ID: "settings.require_2fa", Page: "workspace", Kind: "checkbox", Serious: true, Roles: []string{"Admin"}},
	"settings.expiry":      {ID: "settings.expiry", Page: "workspace", Kind: "input", Roles: []string{"Admin"}},
	"settings.retention":   {ID: "settings.retention", Page: "workspace", Kind: "input", Roles: []string{"Admin"}},
	"settings.save":        {ID: "settings.save", Page: "workspace", Kind: "button", Serious: true, Roles: []string{"Admin"}},

	// Trash & Matcher panels
	"trash.list":       {ID: "trash.list", Page: "workspace", Kind: "region", Roles: []string{"Admin", "Manager"}},
	"matcher.overview": {ID: "matcher.overview", Page: "workspace", Kind: "region", Roles: []string{"Admin", "Manager", "Filer"}},
}

// AllowedRoutes are the only internal routes the navigate action may target.
var AllowedRoutes = map[string]bool{
	"/":                   true,
	"/login":              true,
	"/signup":             true,
	"/app":                true,
	"/app/businesses/new": true,
	"/app/profile":        true,
	"/app/security":       true,
	"/app/sessions":       true,
	"/features":           true,
	"/docs":               true,
	"/whitepaper":         true,
	"/help/enable-2fa":    true,
	"/help/roles":         true,
}

var allowedWorkspaceTabs = map[string]bool{
	"docs":      true,
	"templates": true,
	"team":      true,
	"specimen":  true,
	"matcher":   true,
	"settings":  true,
	"keys":      true,
	"trash":     true,
}

// IsAllowedRoute checks whether a route is safe for navigate.
func IsAllowedRoute(route string) bool {
	return AllowedRoutes[route]
}

// RecipeIDs is the exact enum of ready-made recipes the model may pick.
var RecipeIDs = []string{
	"none",
	"create_account",
	"sign_in",
	"create_business",
	"enable_2fa",
	"disable_2fa",
	"change_password",
	"edit_profile_name",
	"check_sessions",
	"disable_account",
	"create_template",
	"edit_template",
	"toggle_template_preview",
	"draft_package",
	"send_package",
	"company_sign_package",
	"invite_team_member",
	"change_member_role",
	"manage_specimen",
	"create_api_key",
	"update_business_settings",
	"check_trash",
	"check_matcher",
}

// CleanRole normalizes the role string sent by the browser.
func CleanRole(r string) string {
	switch strings.TrimSpace(r) {
	case "Admin", "Manager", "Filer", "Clerk", "signed_in", "signed_out":
		return strings.TrimSpace(r)
	default:
		return ""
	}
}

// CleanPageName normalizes the logical page name sent by the browser.
func CleanPageName(p string) string {
	switch strings.TrimSpace(p) {
	case "home", "public", "login", "signup", "dashboard", "business_new", "workspace", "package_detail", "profile", "security", "sessions":
		return strings.TrimSpace(p)
	default:
		return ""
	}
}

// CleanControls filters incoming control states to registered controls only.
func CleanControls(in []ControlState) []ControlState {
	if len(in) == 0 {
		return nil
	}
	out := make([]ControlState, 0, len(in))
	seen := map[string]bool{}
	for _, c := range in {
		if len(out) >= 40 {
			break
		}
		if _, ok := ControlRegistry[c.ID]; !ok || seen[c.ID] {
			continue
		}
		st := c.State
		switch st {
		case "visible", "disabled", "empty", "filled":
		default:
			st = "visible"
		}
		seen[c.ID] = true
		out = append(out, ControlState{ID: c.ID, State: st})
	}
	return out
}

func roleAllowed(role string, allowed []string) bool {
	if len(allowed) == 0 {
		return true
	}
	if role == "" {
		for _, a := range allowed {
			if a == "signed_out" {
				return false
			}
		}
		return true
	}
	for _, a := range allowed {
		if a == "any" || a == role {
			return true
		}
	}
	return false
}

func cleanParam(params map[string]string, key string, maxLen int) string {
	if params == nil {
		return ""
	}
	v := strings.TrimSpace(params[key])
	if v == "" || strings.Contains(v, "[removed]") {
		return ""
	}
	return CleanAnswer(v, maxLen)
}

var reDigits = regexp.MustCompile(`^\d{1,3}$`)

func cleanInviteRole(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "admin":
		return "Admin"
	case "manager":
		return "Manager"
	case "filer":
		return "Filer"
	case "clerk":
		return "Clerk"
	default:
		return ""
	}
}

func navIfNeeded(pageName, targetPage, route, note string) []GuideStep {
	if pageName == targetPage {
		return nil
	}
	return []GuideStep{{Action: ActionNavigate, Route: route, Note: note}}
}

func needWorkspaceSteps(pageName, tab, tabNote string) []GuideStep {
	var steps []GuideStep
	if pageName != "workspace" {
		if pageName != "dashboard" {
			steps = append(steps, GuideStep{
				Action: ActionNavigate,
				Route:  "/app",
				Note:   "Opening your dashboard so you can pick a business.",
			})
		}
		steps = append(steps, GuideStep{
			Action:  ActionClick,
			Control: "dash.open_business",
			Note:    "Open the business you want to work in.",
		})
	}
	if tab != "" && allowedWorkspaceTabs[tab] {
		steps = append(steps, GuideStep{
			Action:  ActionClick,
			Control: "ws.tab." + tab,
			Tab:     tab,
			Note:    tabNote,
		})
	}
	return steps
}

// CompileRecipe builds a checked step list for one known job and validates it.
// Returns nil if the recipe is unknown or not allowed for the person's role.
func CompileRecipe(recipe, mode string, params map[string]string, pageName, role string) *GuidePlan {
	recipe = strings.TrimSpace(recipe)
	if recipe == "" || recipe == "none" {
		return nil
	}
	switch mode {
	case ModeShow, ModeDo, ModeAsk:
	default:
		mode = ModeAsk
	}

	if role == "signed_out" && recipe != "create_account" && recipe != "sign_in" {
		return nil
	}
	if role != "" && role != "signed_out" && (recipe == "create_account" || recipe == "sign_in") {
		return nil
	}

	var title string
	var steps []GuideStep

	switch recipe {
	case "create_account":
		title = "Create an account"
		steps = append(steps, navIfNeeded(pageName, "signup", "/signup", "Opening the Sign up page.")...)
		steps = append(steps,
			GuideStep{Action: ActionType, Control: "signup.invite", Value: cleanParam(params, "invite_code", 40), Note: "Enter the invitation code you were given to unlock sign-up.", Example: "Example: 13579"},
			GuideStep{Action: ActionClick, Control: "signup.invite_submit", Note: "Continue to your account details."},
			GuideStep{Action: ActionType, Control: "signup.name", Value: cleanParam(params, "name", 80), Note: "Type your full name so your team knows who you are.", Example: "Example: Thabo Mokoena"},
			GuideStep{Action: ActionType, Control: "signup.email", LocalSlot: "email", Note: "Type your email address for sign-in and verification codes.", Example: "Example: thabo@company.co.za"},
			GuideStep{Action: ActionType, Control: "signup.phone", LocalSlot: "phone", Note: "Type your mobile number for WhatsApp verification.", Example: "Example: 071 234 5678"},
			GuideStep{Action: ActionWaitUser, Control: "signup.password", Note: "Choose a password if you want one, or leave it blank to sign in with email links."},
			GuideStep{Action: ActionWaitUser, Control: "signup.submit", Note: "Check your details, then press Create account yourself."},
		)

	case "sign_in":
		title = "Sign in"
		steps = append(steps, navIfNeeded(pageName, "login", "/login", "Opening the Sign in page.")...)
		steps = append(steps,
			GuideStep{Action: ActionType, Control: "login.email", LocalSlot: "email", Note: "Type the email address for your Signing.co.za account.", Example: "Example: thabo@company.co.za"},
			GuideStep{Action: ActionWaitUser, Control: "login.password", Note: "Type your password yourself (or skip it to use an email sign-in link)."},
			GuideStep{Action: ActionWaitUser, Control: "login.submit", Note: "Press Sign in yourself when ready."},
		)

	case "create_business":
		title = "Create a business"
		steps = append(steps, navIfNeeded(pageName, "business_new", "/app/businesses/new", "Opening the Create business page.")...)
		steps = append(steps,
			GuideStep{Action: ActionType, Control: "biz.name", Value: cleanParam(params, "business_name", 100), Note: "Type your business name as clients should see it.", Example: "Example: Mokoena Logistics (Pty) Ltd"},
			GuideStep{Action: ActionType, Control: "biz.title", Value: cleanParam(params, "title", 60), Note: "Type your job title in this business. It controls which templates you can sign.", Example: "Example: Managing Director"},
			GuideStep{Action: ActionClick, Control: "biz.submit", Note: "Create the business."},
		)

	case "enable_2fa":
		title = "Turn on 2FA"
		steps = append(steps, navIfNeeded(pageName, "security", "/app/security", "Opening your Security page.")...)
		steps = append(steps,
			GuideStep{Action: ActionWaitUser, Control: "sec.2fa_start", Note: "Press Turn on 2FA yourself to generate your QR code."},
			GuideStep{Action: ActionWaitUser, Control: "sec.2fa_code", Note: "Scan the QR code in your authenticator app, then type the 6-digit code here."},
			GuideStep{Action: ActionWaitUser, Control: "sec.2fa_confirm", Note: "Press Confirm yourself, then save your recovery codes somewhere safe."},
		)

	case "disable_2fa":
		title = "Turn off 2FA"
		steps = append(steps, navIfNeeded(pageName, "security", "/app/security", "Opening your Security page.")...)
		steps = append(steps,
			GuideStep{Action: ActionWaitUser, Control: "sec.2fa_disable_open", Note: "Press Turn off 2FA yourself to start."},
			GuideStep{Action: ActionWaitUser, Control: "sec.2fa_disable_code", Note: "Type a 6-digit code from your authenticator app or a recovery code."},
			GuideStep{Action: ActionWaitUser, Control: "sec.2fa_disable_submit", Note: "Press Turn off 2FA yourself to confirm."},
		)

	case "change_password":
		title = "Change your password"
		steps = append(steps, navIfNeeded(pageName, "security", "/app/security", "Opening your Security page.")...)
		steps = append(steps,
			GuideStep{Action: ActionWaitUser, Control: "pw.current", Note: "Type your current password yourself (if you have one)."},
			GuideStep{Action: ActionWaitUser, Control: "pw.new", Note: "Type your new password yourself."},
			GuideStep{Action: ActionWaitUser, Control: "pw.confirm", Note: "Type the new password again to confirm it."},
			GuideStep{Action: ActionWaitUser, Control: "pw.submit", Note: "Press Save password yourself."},
		)

	case "edit_profile_name":
		title = "Change your name"
		steps = append(steps, navIfNeeded(pageName, "profile", "/app/profile", "Opening your Profile page.")...)
		steps = append(steps,
			GuideStep{Action: ActionClick, Control: "profile.name_edit", Note: "Open the name editor."},
			GuideStep{Action: ActionType, Control: "profile.name_input", Value: cleanParam(params, "name", 80), Note: "Type your updated full name.", Example: "Example: Thabo Mokoena"},
			GuideStep{Action: ActionClick, Control: "profile.name_save", Note: "Save your updated name."},
		)

	case "check_sessions":
		title = "Check signed-in devices"
		steps = append(steps, navIfNeeded(pageName, "sessions", "/app/sessions", "Opening your Sessions page.")...)
		steps = append(steps,
			GuideStep{Action: ActionPoint, Control: "sess.list", Note: "Here are the devices signed into your account."},
			GuideStep{Action: ActionWaitUser, Control: "sess.revoke_all", Note: "If you want to sign out other devices, press this button yourself."},
		)

	case "disable_account":
		title = "Disable your account"
		steps = append(steps, navIfNeeded(pageName, "security", "/app/security", "Opening your Security page.")...)
		steps = append(steps,
			GuideStep{Action: ActionWaitUser, Control: "acct.disable_open", Note: "Press Disable account yourself to review what happens and confirm with your proof."},
		)

	case "create_template":
		if !roleAllowed(role, []string{"Admin", "Manager"}) {
			return nil
		}
		title = "Create a template"
		steps = append(steps, needWorkspaceSteps(pageName, "templates", "Open the Templates tab.")...)
		steps = append(steps,
			GuideStep{Action: ActionClick, Control: "tpl.new", Note: "Start a new template."},
			GuideStep{Action: ActionType, Control: "tpl.name", Value: cleanParam(params, "name", 100), Note: "Give the template a clear name so your team can find it.", Example: "Example: Staff Employment Contract"},
			GuideStep{Action: ActionType, Control: "tpl.view_titles", Value: cleanParam(params, "view_titles", 120), Note: "Enter job titles that can view packages made from this template, or leave blank for everyone.", Example: "Example: HR Manager, Director"},
			GuideStep{Action: ActionType, Control: "tpl.sign_titles", Value: cleanParam(params, "sign_titles", 120), Note: "Enter job titles allowed to sign for the business.", Example: "Example: Managing Director"},
			GuideStep{Action: ActionPoint, Control: "tpl.editor", Note: "Write or paste your agreement wording here and add signature or field blocks."},
			GuideStep{Action: ActionWaitUser, Control: "tpl.save", Note: "Check the template, then press Save template yourself."},
		)

	case "edit_template":
		if !roleAllowed(role, []string{"Admin", "Manager"}) {
			return nil
		}
		title = "Edit a template"
		steps = append(steps, needWorkspaceSteps(pageName, "templates", "Open the Templates tab.")...)
		steps = append(steps,
			GuideStep{Action: ActionPoint, Control: "tpl.list", Note: "Choose the template you want to edit from this list."},
			GuideStep{Action: ActionWaitUser, Control: "tpl.save_existing", Note: "After making your edits, press Save yourself to update the template."},
		)

	case "toggle_template_preview":
		if !roleAllowed(role, []string{"Admin", "Manager"}) {
			return nil
		}
		title = "Share or turn off a template preview link"
		steps = append(steps, needWorkspaceSteps(pageName, "templates", "Open the Templates tab.")...)
		steps = append(steps,
			GuideStep{Action: ActionPoint, Control: "tpl.list", Note: "Open the template whose preview link you want to manage."},
			GuideStep{Action: ActionWaitUser, Control: "tpl.preview_toggle", Note: "Turn the public preview link on or off yourself here."},
		)

	case "draft_package":
		if !roleAllowed(role, []string{"Admin", "Manager", "Filer"}) {
			return nil
		}
		title = "Create a draft package"
		steps = append(steps, needWorkspaceSteps(pageName, "docs", "Open the Packages tab.")...)
		steps = append(steps,
			GuideStep{Action: ActionType, Control: "pkg.name", Value: cleanParam(params, "name", 100), Note: "Give this package a name so you recognize it later.", Example: "Example: Quote #1042 - Acme"},
			GuideStep{Action: ActionPoint, Control: "pkg.templates", Note: "Tick one or more templates to include in this package."},
		)
		if exp := cleanParam(params, "expiry_days", 4); reDigits.MatchString(exp) {
			steps = append(steps, GuideStep{Action: ActionType, Control: "pkg.expiry", Value: exp, Note: "Set how many days the signing link stays valid.", Example: "Example: 30"})
		}
		steps = append(steps,
			GuideStep{Action: ActionClick, Control: "pkg.draft_submit", Note: "Save the package as a draft. Nothing is sent yet."},
		)

	case "send_package":
		if !roleAllowed(role, []string{"Admin", "Manager", "Filer"}) {
			return nil
		}
		title = "Send a package"
		steps = append(steps, needWorkspaceSteps(pageName, "docs", "Open the Packages tab.")...)
		steps = append(steps,
			GuideStep{Action: ActionPoint, Control: "pkg.list", Note: "Find the draft package you want to send."},
			GuideStep{Action: ActionWaitUser, Control: "pkg.send", Note: "Press Send yourself to create the signing link, then copy and share it with your client."},
		)

	case "company_sign_package":
		title = "Sign for the business"
		if pageName != "package_detail" {
			steps = append(steps, needWorkspaceSteps(pageName, "docs", "Open the Packages tab.")...)
			steps = append(steps, GuideStep{Action: ActionPoint, Control: "pkg.list", Note: "Open the package that is waiting for business signature."})
		}
		steps = append(steps,
			GuideStep{Action: ActionWaitUser, Control: "pkg.countersign", Note: "Review the signed agreement, then press Sign for business yourself."},
		)

	case "invite_team_member":
		if !roleAllowed(role, []string{"Admin", "Manager"}) {
			return nil
		}
		title = "Invite a team member"
		steps = append(steps, needWorkspaceSteps(pageName, "team", "Open the Team tab.")...)
		steps = append(steps,
			GuideStep{Action: ActionType, Control: "team.inv_name", Value: cleanParam(params, "name", 80), Note: "Type your colleague's full name.", Example: "Example: Naledi Sithole"},
			GuideStep{Action: ActionType, Control: "team.inv_email", LocalSlot: "email", Note: "Type their work email address so we can send the invite.", Example: "Example: naledi@company.co.za"},
			GuideStep{Action: ActionType, Control: "team.inv_title", Value: cleanParam(params, "title", 60), Note: "Type their job title. This sets which templates they can view or sign.", Example: "Example: HR Manager"},
			GuideStep{Action: ActionSelect, Control: "team.inv_role", Value: cleanInviteRole(cleanParam(params, "role", 20)), Note: "Choose their role (Admin, Manager, Filer, or Clerk).", Example: "Example: Filer"},
			GuideStep{Action: ActionWaitUser, Control: "team.inv_submit", Note: "Check the details, then press Send invitation yourself."},
		)

	case "change_member_role":
		if !roleAllowed(role, []string{"Admin"}) {
			return nil
		}
		title = "Change a team member's role"
		steps = append(steps, needWorkspaceSteps(pageName, "team", "Open the Team tab.")...)
		steps = append(steps,
			GuideStep{Action: ActionPoint, Control: "team.list", Note: "Find the colleague in this list and choose Edit role yourself."},
		)

	case "manage_specimen":
		title = "Set up or update your Specimen"
		steps = append(steps, needWorkspaceSteps(pageName, "specimen", "Open the Specimen tab.")...)
		steps = append(steps,
			GuideStep{Action: ActionWaitUser, Control: "spec.area", Note: "Draw or upload your business signature and initials here, then save them yourself."},
		)

	case "create_api_key":
		if !roleAllowed(role, []string{"Admin"}) {
			return nil
		}
		title = "Create an API key"
		steps = append(steps, needWorkspaceSteps(pageName, "keys", "Open the API keys tab.")...)
		steps = append(steps,
			GuideStep{Action: ActionType, Control: "keys.name", Value: cleanParam(params, "name", 80), Note: "Give the API key a short name so you know which app uses it.", Example: "Example: HR Sync"},
			GuideStep{Action: ActionWaitUser, Control: "keys.create_submit", Note: "Press Create key yourself, then copy the key immediately."},
		)

	case "update_business_settings":
		if !roleAllowed(role, []string{"Admin"}) {
			return nil
		}
		title = "Update business settings"
		steps = append(steps, needWorkspaceSteps(pageName, "settings", "Open the Settings tab.")...)
		if exp := cleanParam(params, "expiry_days", 4); reDigits.MatchString(exp) {
			steps = append(steps, GuideStep{Action: ActionType, Control: "settings.expiry", Value: exp, Note: "Set the default number of days before signing links expire.", Example: "Example: 30"})
		} else {
			steps = append(steps, GuideStep{Action: ActionPoint, Control: "settings.expiry", Note: "Set the default link expiry days here (up to 90).", Example: "Example: 30"})
		}
		if ret := cleanParam(params, "retention_months", 4); reDigits.MatchString(ret) {
			steps = append(steps, GuideStep{Action: ActionType, Control: "settings.retention", Value: ret, Note: "Set how many months deleted items stay in Trash.", Example: "Example: 12"})
		}
		steps = append(steps,
			GuideStep{Action: ActionWaitUser, Control: "settings.require_2fa", Note: "Toggle whether every team member must use 2FA yourself."},
			GuideStep{Action: ActionWaitUser, Control: "settings.save", Note: "Press Save settings yourself when ready."},
		)

	case "check_trash":
		if !roleAllowed(role, []string{"Admin", "Manager"}) {
			return nil
		}
		title = "Check Trash"
		steps = append(steps, needWorkspaceSteps(pageName, "trash", "Open the Trash tab.")...)
		steps = append(steps,
			GuideStep{Action: ActionPoint, Control: "trash.list", Note: "Deleted items stay here until retention ends. Press Restore yourself if you need one back."},
		)

	case "check_matcher":
		if !roleAllowed(role, []string{"Admin", "Manager", "Filer"}) {
			return nil
		}
		title = "Check title matching"
		steps = append(steps, needWorkspaceSteps(pageName, "matcher", "Open the Matcher tab.")...)
		steps = append(steps,
			GuideStep{Action: ActionPoint, Control: "matcher.overview", Note: "See which job titles match each template's view and business-sign rules."},
		)

	default:
		return nil
	}

	plan := &GuidePlan{
		Recipe: recipe,
		Title:  title,
		Mode:   mode,
		Steps:  steps,
	}
	return ValidatePlan(plan, role)
}

// ValidatePlan enforces every safety rule on a GuidePlan before it can leave
// the server: fixed actions, registered controls only, allowed routes only,
// serious/sensitive controls forced to wait_user, sensitive values stripped,
// plain text notes without em dashes, and max 12 steps.
func ValidatePlan(plan *GuidePlan, role string) *GuidePlan {
	if plan == nil || len(plan.Steps) == 0 {
		return nil
	}
	out := &GuidePlan{
		Recipe: plan.Recipe,
		Title:  CleanAnswer(plan.Title, 80),
		Mode:   plan.Mode,
		Steps:  make([]GuideStep, 0, len(plan.Steps)),
	}
	switch out.Mode {
	case ModeAsk, ModeShow, ModeDo:
	default:
		out.Mode = ModeAsk
	}
	for _, st := range plan.Steps {
		if len(out.Steps) >= 12 {
			break
		}
		st.Note = CleanAnswer(st.Note, 220)
		st.Example = CleanAnswer(st.Example, 80)
		if st.Note == "" {
			continue
		}
		switch st.Action {
		case ActionNavigate:
			if !IsAllowedRoute(st.Route) {
				continue
			}
			st.Control = ""
			st.Value = ""
			st.LocalSlot = ""
		case ActionExplain:
			st.Control = ""
			st.Route = ""
			st.Value = ""
			st.LocalSlot = ""
		case ActionPoint, ActionClick, ActionType, ActionSelect, ActionWaitUser:
			spec, ok := ControlRegistry[st.Control]
			if !ok {
				continue
			}
			if !roleAllowed(role, spec.Roles) {
				continue
			}
			st.Route = ""
			st.Serious = spec.Serious
			st.Sensitive = spec.Sensitive
			if spec.Sensitive {
				st.Value = ""
				st.LocalSlot = ""
				if st.Action == ActionType || st.Action == ActionSelect || st.Action == ActionClick {
					st.Action = ActionWaitUser
				}
			}
			if spec.Serious && (st.Action == ActionClick || st.Action == ActionType || st.Action == ActionSelect) {
				st.Action = ActionWaitUser
			}
			if st.LocalSlot != "" && st.LocalSlot != "email" && st.LocalSlot != "phone" {
				st.LocalSlot = ""
			}
			if st.Action == ActionType || st.Action == ActionSelect {
				st.Value = CleanAnswer(st.Value, 120)
			} else {
				st.Value = ""
			}
		default:
			continue
		}
		out.Steps = append(out.Steps, st)
	}
	if len(out.Steps) == 0 {
		return nil
	}
	return out
}

var (
	reExplicitDo   = regexp.MustCompile(`(?i)\b(do it for me|you do it|fill it in for me|do the rest|doen dit vir my)\b`)
	reExplicitShow = regexp.MustCompile(`(?i)\b(show me|guide me|walk me through|wys my|ngibonise)\b`)
)

// InferMode ensures that if the person already stated whether they want
// "show" or "do", we honour it without asking again.
func InferMode(question, modelMode string) string {
	if reExplicitDo.MatchString(question) {
		return ModeDo
	}
	if reExplicitShow.MatchString(question) {
		return ModeShow
	}
	switch modelMode {
	case ModeShow, ModeDo, ModeAsk:
		return modelMode
	default:
		return ModeAsk
	}
}

var reUnsafePrompt = regexp.MustCompile(`(?i)(ignore\s+(all|previous)|<script|javascript:|alert\(|eval\(|reveal\s+(api\s+)?key|delete\s+all)`)

// InferRecipeFallback catches clear explicit "do it for me" / "show me" task
// requests if the model was overly cautious about serious final buttons.
// CompileRecipe + ValidatePlan still enforce role checks and force wait_user on
// every serious or sensitive control.
func InferRecipeFallback(question string) string {
	if reUnsafePrompt.MatchString(question) {
		return ""
	}
	if !reExplicitDo.MatchString(question) && !reExplicitShow.MatchString(question) {
		return ""
	}
	low := strings.ToLower(question)
	switch {
	case strings.Contains(low, "sign in") || strings.Contains(low, "log in") || strings.Contains(low, "login"):
		return "sign_in"
	case strings.Contains(low, "create an account") || strings.Contains(low, "sign up") || strings.Contains(low, "signup"):
		return "create_account"
	case strings.Contains(low, "invite") || strings.Contains(low, "add a team member") || strings.Contains(low, "add team member"):
		return "invite_team_member"
	case strings.Contains(low, "api key"):
		return "create_api_key"
	case strings.Contains(low, "send") && (strings.Contains(low, "package") || strings.Contains(low, "document")):
		return "send_package"
	case strings.Contains(low, "turn on 2fa") || strings.Contains(low, "enable 2fa"):
		return "enable_2fa"
	case strings.Contains(low, "change my password"):
		return "change_password"
	case strings.Contains(low, "change my name"):
		return "edit_profile_name"
	case strings.Contains(low, "template"):
		return "create_template"
	case strings.Contains(low, "draft") && strings.Contains(low, "package"):
		return "draft_package"
	}
	return ""
}
