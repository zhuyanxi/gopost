// Package ui builds the GoPost native user interface with MyGo's
// immediate-mode ui package.
package ui

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/gopost/gopost/internal/engine"
	"github.com/gopost/gopost/internal/importer"
	"github.com/gopost/gopost/internal/model"
	"github.com/gopost/gopost/internal/store"
)

var httpMethods = []string{"GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS"}

// App holds all mutable UI state. The view reads it on the main thread.
type App struct {
	win *mygo.Window
	st  *store.Store
	eng *engine.Engine

	collections    []model.Collection
	requests       []model.Request
	selectedCollID string
	active         *model.Request

	protocolIdx int

	// Working copies of the active request's fields, bound to inputs.
	wMethodIdx  int
	wURL        string
	wWSURL      string
	wWSInitial  string
	wTarget     string
	wService    string
	wGRPCMethod string
	wGRPCBody   string
	wTransport  int
	wCommand    string
	wArgs       string
	wMCPURL     string
	wMCPMethod  string
	wMCPParams  string
	wBodyKind   int
	wBody       string
	headers     []model.KeyValue
	query       []model.KeyValue
	metadata    []model.KeyValue

	newHeaderK, newHeaderV string
	newQueryK, newQueryV   string
	newMetaK, newMetaV     string

	resp    *model.Response
	running bool
	status  string

	tab        int // 0 request, 1 history, 2 environments
	history    []model.HistoryEntry
	envs       []model.Environment
	envName    string
	newEnvK    string
	newEnvV    string
	activeEnvI int

	importStatus string
}

// New creates the app state and loads persisted data.
func New(st *store.Store, eng *engine.Engine) *App {
	a := &App{st: st, eng: eng, tab: 0, activeEnvI: -1, status: "Ready"}
	a.reload()
	if len(a.collections) > 0 {
		a.selectedCollID = a.collections[0].ID
		a.reloadRequests()
	}
	if len(a.envs) > 0 {
		a.activeEnvI = 0
	}
	return a
}

// AttachWindow stores the window handle for async updates.
func (a *App) AttachWindow(w *mygo.Window) { a.win = w }

// reload loads collections, history and environments from the store.
func (a *App) reload() {
	var err error
	if a.collections, err = a.st.Collections(); err != nil {
		a.status = "load collections: " + err.Error()
	}
	if a.history, err = a.st.History(50); err != nil {
		a.status = "load history: " + err.Error()
	}
	if a.envs, err = a.st.Environments(); err != nil {
		a.status = "load environments: " + err.Error()
	}
}

func (a *App) reloadRequests() {
	var err error
	if a.requests, err = a.st.Requests(a.selectedCollID); err != nil {
		a.status = "load requests: " + err.Error()
	}
}

// View is the root view function.
func (a *App) View(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Fill().Children(func() {
		a.topBar(c, t)
		ui.Row(c).Fill().Gap(0).Children(func() {
			a.sidebar(c, t)
			ui.Box(c).Grow(1).FillHeight().Background(t.Surface).Children(func() {
				a.mainArea(c, t)
			})
		})
		a.statusBar(c, t)
	})
}

func (a *App) topBar(c *ui.Context, t *ui.Theme) {
	ui.Row(c).Padding(10, 14).Gap(10).AlignItems(ui.Center).Children(func() {
		ui.Text(c, "GoPost").FontSize(16).Bold().Grow(1)
		if ui.Button(c.Key("newcoll"), "New Collection").Clicked() {
			a.newCollection()
		}
		if ui.Button(c.Key("import"), "Import Spec").Clicked() {
			a.importSpec()
		}
	})
}

func (a *App) statusBar(c *ui.Context, t *ui.Theme) {
	ui.Row(c).Padding(6, 14).Children(func() {
		text := a.status
		if a.resp != nil {
			text += fmt.Sprintf("  |  %s %d in %s", a.resp.Protocol, a.resp.Status, a.resp.Duration.Round(1e6))
		}
		ui.Text(c, text).FontSize(11).TextColor(t.TextMuted)
	})
}

func (a *App) sidebar(c *ui.Context, t *ui.Theme) {
	ui.Column(c).Width(250).FillHeight().Padding(10).Gap(6).Children(func() {
		ui.Text(c, "COLLECTIONS").FontSize(11).Bold().TextColor(t.TextMuted)
		ui.Scroll(c).Fill().Children(func() {
			ui.Column(c).Gap(2).Children(func() {
				for i := range a.collections {
					coll := a.collections[i]
					selected := coll.ID == a.selectedCollID
					row := ui.Row(c.Key("coll"+coll.ID)).Padding(8, 10).Gap(6).AlignItems(ui.Center).Radius(8)
					if selected {
						row.Background(t.Accent.Alpha(0.28))
					}
					row.Children(func() {
						ui.Text(c, coll.Name).Grow(1).FontSize(13)
						if coll.Source != "manual" {
							ui.Text(c, "↓").FontSize(10).TextColor(t.TextMuted)
						}
					})
					if row.Clicked() {
						a.selectedCollID = coll.ID
						a.reloadRequests()
						a.active = nil
						a.resp = nil
					}
				}
			})
		})
		ui.Text(c, "REQUESTS").FontSize(11).Bold().TextColor(t.TextMuted)
		ui.Scroll(c).Fill().Children(func() {
			ui.Column(c).Gap(2).Children(func() {
				for i := range a.requests {
					req := a.requests[i]
					active := a.active != nil && a.active.ID == req.ID
					label := string(req.Protocol) + "  " + req.Name
					row := ui.Row(c.Key("req"+req.ID)).Padding(7, 10).Radius(8)
					if active {
						row.Background(t.Accent.Alpha(0.40))
					}
					row.Children(func() {
						ui.Text(c, label).FontSize(12).Grow(1)
					})
					if row.Clicked() {
						a.selectRequest(req)
					}
				}
				if len(a.requests) == 0 {
					ui.Text(c, "No requests yet").FontSize(12).TextColor(t.TextMuted)
				}
			})
		})
		if ui.PrimaryButton(c.Key("newreq"), "+ New Request").Clicked() {
			a.newRequest()
		}
	})
}

func (a *App) mainArea(c *ui.Context, t *ui.Theme) {
	ui.Column(c).Fill().Children(func() {
		ui.Segmented(c, &a.tab, "Request", "History", "Environments").Label("Main tabs").Padding(10, 12)
		switch a.tab {
		case 0:
			a.requestPanel(c, t)
		case 1:
			a.historyPanel(c, t)
		case 2:
			a.envPanel(c, t)
		}
	})
}

func (a *App) requestPanel(c *ui.Context, t *ui.Theme) {
	if a.active == nil {
		ui.Column(c).Fill().Center().Children(func() {
			ui.Text(c, "Select a request on the left, or create a new one.").TextColor(t.TextMuted)
		})
		return
	}
	ui.Column(c).Fill().Gap(0).Children(func() {
		// Name and protocol row.
		ui.Row(c).Padding(8, 12).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.TextInput(c.Key("reqname"), &a.active.Name).Label("Request name").Grow(1)
			ui.Segmented(c, &a.protocolIdx, "HTTP", "WebSocket", "gRPC", "MCP").Label("Protocol")
			if ui.Button(c.Key("savereq"), "Save").Clicked() {
				a.saveActive()
			}
			if ui.Button(c.Key("delreq"), "Delete").Clicked() {
				a.deleteActive()
			}
		})
		// Request editor (top half) and response (bottom half).
		ui.Row(c).Fill().Gap(0).Children(func() {
			ui.Scroll(c).Grow(1).FillHeight().Children(func() {
				ui.Column(c).Padding(8, 12).Gap(8).Children(func() {
					a.protocolEditor(c, t)
				})
			})
			ui.Box(c).Width(1).FillHeight().Background(t.Border)
			ui.Scroll(c).Grow(1).FillHeight().Children(func() {
				ui.Column(c).Padding(8, 12).Gap(8).Children(func() {
					a.responseView(c, t)
				})
			})
		})
	})
}

func (a *App) protocolEditor(c *ui.Context, t *ui.Theme) {
	switch model.AllProtocols[a.protocolIdx] {
	case model.ProtocolHTTP:
		ui.Row(c).Gap(8).Children(func() {
			ui.Segmented(c, &a.wMethodIdx, httpMethods...).Label("Method")
			ui.TextInput(c.Key("url"), &a.wURL).Placeholder("https://api.example.com/path").Label("URL").Grow(1)
			if ui.PrimaryButton(c.Key("send"), "Send").Disabled(a.running).Clicked() {
				a.send()
			}
		})
		a.kvSection(c, t, "Headers", &a.headers, &a.newHeaderK, &a.newHeaderV, "hdr")
		a.kvSection(c, t, "Query params", &a.query, &a.newQueryK, &a.newQueryV, "qry")
		ui.Text(c, "Body").FontSize(12).Bold().TextColor(t.TextMuted)
		ui.Segmented(c, &a.wBodyKind, "none", "JSON", "text").Label("Body type")
		if a.wBodyKind != 0 {
			ui.TextArea(c.Key("body"), &a.wBody).Height(180).Label("Body")
		}
	case model.ProtocolWebSocket:
		ui.Row(c).Gap(8).Children(func() {
			ui.TextInput(c.Key("wsurl"), &a.wWSURL).Placeholder("wss://echo.example.com").Label("URL").Grow(1)
			if ui.PrimaryButton(c.Key("wsend"), "Connect").Disabled(a.running).Clicked() {
				a.send()
			}
		})
		a.kvSection(c, t, "Handshake headers", &a.headers, &a.newHeaderK, &a.newHeaderV, "ws-hdr")
		ui.Text(c, "Initial message").FontSize(12).Bold().TextColor(t.TextMuted)
		ui.TextArea(c.Key("wsinit"), &a.wWSInitial).Height(100).Label("Initial message")
	case model.ProtocolGRPC:
		ui.Row(c).Gap(8).Children(func() {
			ui.TextInput(c.Key("target"), &a.wTarget).Placeholder("localhost:50051").Label("Target").Grow(1)
			if ui.PrimaryButton(c.Key("grpcend"), "Invoke").Disabled(a.running).Clicked() {
				a.send()
			}
		})
		ui.Row(c).Gap(8).Children(func() {
			ui.TextInput(c.Key("svc"), &a.wService).Placeholder("package.Service").Label("Service").Grow(1)
			ui.TextInput(c.Key("mth"), &a.wGRPCMethod).Placeholder("Method").Label("Method").Grow(1)
		})
		a.kvSection(c, t, "Metadata", &a.metadata, &a.newMetaK, &a.newMetaV, "meta")
		ui.Text(c, "JSON request body").FontSize(12).Bold().TextColor(t.TextMuted)
		ui.TextArea(c.Key("grpcbody"), &a.wGRPCBody).Height(160).Label("JSON body")
	case model.ProtocolMCP:
		ui.Row(c).Gap(8).Children(func() {
			ui.Segmented(c, &a.wTransport, "stdio", "HTTP").Label("Transport")
			if ui.PrimaryButton(c.Key("mcpsend"), "Call").Disabled(a.running).Clicked() {
				a.send()
			}
		})
		if a.wTransport == 0 {
			ui.Row(c).Gap(8).Children(func() {
				ui.TextInput(c.Key("cmd"), &a.wCommand).Placeholder("npx").Label("Command").Grow(1)
			})
			ui.TextInput(c.Key("args"), &a.wArgs).Placeholder("-y @modelcontextprotocol/server-filesystem /tmp").Label("Args (space separated)")
			a.kvSection(c, t, "Environment", &a.headers, &a.newHeaderK, &a.newHeaderV, "mcp-env")
		} else {
			ui.TextInput(c.Key("mcpurl"), &a.wMCPURL).Placeholder("http://localhost:3000/mcp").Label("URL")
			a.kvSection(c, t, "Headers", &a.headers, &a.newHeaderK, &a.newHeaderV, "mcp-hdr")
		}
		ui.TextInput(c.Key("mcpmethod"), &a.wMCPMethod).Label("Method (tools/list, tools/call, ...)")
		ui.Text(c, "JSON params").FontSize(12).Bold().TextColor(t.TextMuted)
		ui.TextArea(c.Key("mcpparams"), &a.wMCPParams).Height(140).Label("Params JSON")
	}
}

func (a *App) kvSection(c *ui.Context, t *ui.Theme, title string, pairs *[]model.KeyValue, newK, newV *string, keyPrefix string) {
	ui.Text(c, title).FontSize(12).Bold().TextColor(t.TextMuted)
	ui.Column(c).Gap(4).Children(func() {
		for i := range *pairs {
			idx := i
			ui.Row(c.Key(fmt.Sprintf("%s%d", keyPrefix, idx))).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.TextInput(c.Key(keyPrefix+"k"+strconv.Itoa(idx)), &(*pairs)[idx].Key).Label("Key").Grow(1)
				ui.TextInput(c.Key(keyPrefix+"v"+strconv.Itoa(idx)), &(*pairs)[idx].Value).Label("Value").Grow(1)
				if ui.Button(c.Key(keyPrefix+"x"+strconv.Itoa(idx)), "×").Clicked() {
					a.removePair(pairs, idx)
				}
			})
		}
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.TextInput(c.Key(keyPrefix+"nk"), newK).Placeholder("key").Label("New key").Grow(1)
			ui.TextInput(c.Key(keyPrefix+"nv"), newV).Placeholder("value").Label("New value").Grow(1)
			if ui.Button(c.Key(keyPrefix+"add"), "+").Clicked() {
				a.addPair(pairs, *newK, *newV)
				*newK, *newV = "", ""
			}
		})
	})
}

func (a *App) removePair(pairs *[]model.KeyValue, idx int) {
	if idx < 0 || idx >= len(*pairs) {
		return
	}
	*pairs = append((*pairs)[:idx], (*pairs)[idx+1:]...)
}

func (a *App) addPair(pairs *[]model.KeyValue, k, v string) {
	if strings.TrimSpace(k) == "" {
		return
	}
	*pairs = append(*pairs, model.KeyValue{Key: k, Value: v, Enabled: true})
}

func (a *App) responseView(c *ui.Context, t *ui.Theme) {
	ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
		ui.Text(c, "RESPONSE").FontSize(12).Bold().TextColor(t.TextMuted).Grow(1)
		if a.running {
			ui.Text(c, "Running...").FontSize(12)
		}
	})
	if a.resp == nil {
		ui.Text(c, "No response yet. Configure the request and press Send.").TextColor(t.TextMuted)
		return
	}
	if a.resp.Error != "" {
		ui.Text(c, "Error: "+a.resp.Error).TextColor(t.Danger)
	}
	ui.Row(c).Gap(12).Children(func() {
		ui.Text(c, fmt.Sprintf("Status: %d %s", a.resp.Status, a.resp.StatusText)).FontSize(13).Bold()
		ui.Text(c, fmt.Sprintf("Time: %s", a.resp.Duration.Round(1e6))).FontSize(13)
		ui.Text(c, fmt.Sprintf("Size: %d B", a.resp.Size)).FontSize(13)
	})
	if len(a.resp.Headers) > 0 {
		ui.Text(c, "Headers").FontSize(12).Bold().TextColor(t.TextMuted)
		ui.Column(c).Gap(1).Children(func() {
			for _, h := range a.resp.Headers {
				ui.Text(c, h.Key+": "+h.Value).FontSize(11)
			}
		})
	}
	ui.Text(c, "Body").FontSize(12).Bold().TextColor(t.TextMuted)
	ui.TextArea(c.Key("respbody"), &a.resp.Body).Height(400).Label("Response body")
}

func (a *App) historyPanel(c *ui.Context, t *ui.Theme) {
	ui.Row(c).Padding(8, 12).Children(func() {
		ui.Text(c, "Recent executions").FontSize(13).Bold().Grow(1)
		if ui.Button(c.Key("clearhist"), "Clear").Clicked() {
			a.clearHistory()
		}
	})
	ui.Scroll(c).Fill().Children(func() {
		ui.Column(c).Padding(8, 12).Gap(4).Children(func() {
			for _, h := range a.history {
				ui.Row(c).Padding(8, 10).Gap(10).AlignItems(ui.Center).Background(t.Surface).Radius(8).Children(func() {
					ui.Text(c, h.Name).Grow(1).FontSize(12)
					ui.Text(c, string(h.Protocol)).FontSize(11).TextColor(t.TextMuted)
					ui.Text(c, fmt.Sprint(h.Status)).FontSize(11)
					ui.Text(c, h.Duration.Round(1e6).String()).FontSize(11).TextColor(t.TextMuted)
				})
			}
			if len(a.history) == 0 {
				ui.Text(c, "No history yet.").TextColor(t.TextMuted)
			}
		})
	})
}

func (a *App) envPanel(c *ui.Context, t *ui.Theme) {
	ui.Column(c).Fill().Gap(8).Children(func() {
		ui.Row(c).Padding(8, 12).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.TextInput(c.Key("envname"), &a.envName).Label("Environment name").Grow(1)
			if ui.Button(c.Key("savenv"), "Save").Clicked() {
				a.saveEnvironment()
			}
		})
		ui.Text(c, "Use {{variable}} in requests to inject values from the active environment.").FontSize(11).TextColor(t.TextMuted).Padding(0, 12)
		ui.Row(c).Padding(0, 12).Gap(8).Children(func() {
			names := make([]string, 0, len(a.envs))
			for _, e := range a.envs {
				names = append(names, e.Name)
			}
			if len(names) > 0 {
				ui.Segmented(c, &a.activeEnvI, names...).Label("Active environment")
			}
		})
		a.kvSection(c, t, "Variables", a.activeVars(), &a.newEnvK, &a.newEnvV, "env")
	})
}

func (a *App) activeVars() *[]model.KeyValue {
	if a.activeEnvI >= 0 && a.activeEnvI < len(a.envs) {
		return &a.envs[a.activeEnvI].Variables
	}
	return &[]model.KeyValue{}
}

// ---- actions -------------------------------------------------------------

func (a *App) newCollection() {
	name := fmt.Sprintf("Collection %d", len(a.collections)+1)
	coll := &model.Collection{ID: fmt.Sprintf("col_%d", nowNano()), Name: name, Source: "manual"}
	if err := a.st.CreateCollection(coll); err != nil {
		a.status = err.Error()
		return
	}
	a.reload()
	a.selectedCollID = coll.ID
	a.reloadRequests()
	a.status = "Created " + name
}

func (a *App) newRequest() {
	if a.selectedCollID == "" {
		a.status = "Create a collection first"
		return
	}
	r := model.NewRequest(a.selectedCollID, model.ProtocolHTTP)
	if err := a.st.SaveRequest(r); err != nil {
		a.status = err.Error()
		return
	}
	a.reloadRequests()
	a.selectRequest(*r)
	a.status = "Created request"
}

func (a *App) selectRequest(r model.Request) {
	cp := r
	a.active = &cp
	a.protocolIdx = protocolIndex(r.Protocol)
	a.syncFromActive()
	a.resp = nil
}

func protocolIndex(p model.Protocol) int {
	for i, v := range model.AllProtocols {
		if v == p {
			return i
		}
	}
	return 0
}

func (a *App) syncFromActive() {
	r := a.active
	if r == nil {
		return
	}
	a.headers = []model.KeyValue{}
	a.query = []model.KeyValue{}
	a.metadata = []model.KeyValue{}
	switch r.Protocol {
	case model.ProtocolHTTP:
		if h := r.HTTP; h != nil {
			a.wMethodIdx = methodIndex(h.Method)
			a.wURL = h.URL
			a.wBody = h.Body
			a.wBodyKind = bodyKindIndex(h.BodyKind)
			a.headers = cloneKV(h.Headers)
			a.query = cloneKV(h.Query)
		}
	case model.ProtocolWebSocket:
		if w := r.WebSocket; w != nil {
			a.wWSURL = w.URL
			a.wWSInitial = w.InitialMessage
			a.headers = cloneKV(w.Headers)
		}
	case model.ProtocolGRPC:
		if g := r.GRPC; g != nil {
			a.wTarget = g.Target
			a.wService = g.Service
			a.wGRPCMethod = g.Method
			a.wGRPCBody = g.JSONBody
			a.metadata = cloneKV(g.Metadata)
		}
	case model.ProtocolMCP:
		if m := r.MCP; m != nil {
			a.wTransport = transportIndex(m.Transport)
			a.wCommand = m.Command
			a.wArgs = strings.Join(m.Args, " ")
			a.wMCPURL = m.URL
			a.wMCPMethod = m.Method
			a.wMCPParams = m.Params
			if m.Transport == model.MCPStdio {
				a.headers = cloneKV(m.Env)
			} else {
				a.headers = cloneKV(m.Headers)
			}
		}
	}
}

func cloneKV(in []model.KeyValue) []model.KeyValue {
	out := make([]model.KeyValue, len(in))
	copy(out, in)
	return out
}

func methodIndex(m model.HTTPMethod) int {
	for i, v := range httpMethods {
		if v == string(m) {
			return i
		}
	}
	return 0
}

func bodyKindIndex(k model.BodyKind) int {
	switch k {
	case model.BodyJSON:
		return 1
	case model.BodyText, model.BodyForm, model.BodyGraphQL:
		return 2
	}
	return 0
}

func bodyKindFromIndex(i int) model.BodyKind {
	switch i {
	case 1:
		return model.BodyJSON
	case 2:
		return model.BodyText
	}
	return model.BodyNone
}

func transportIndex(t model.MCPTransport) int {
	if t == model.MCPStreamableHTTP {
		return 1
	}
	return 0
}

// syncToActive writes working edits back into the active request model.
func (a *App) syncToActive() {
	r := a.active
	if r == nil {
		return
	}
	r.Protocol = model.AllProtocols[a.protocolIdx]
	switch r.Protocol {
	case model.ProtocolHTTP:
		if r.HTTP == nil {
			r.HTTP = &model.HTTPRequest{}
		}
		r.HTTP.Method = model.HTTPMethod(httpMethods[a.wMethodIdx])
		r.HTTP.URL = a.wURL
		r.HTTP.Headers = cloneKV(a.headers)
		r.HTTP.Query = cloneKV(a.query)
		r.HTTP.BodyKind = bodyKindFromIndex(a.wBodyKind)
		r.HTTP.Body = a.wBody
	case model.ProtocolWebSocket:
		if r.WebSocket == nil {
			r.WebSocket = &model.WebSocketRequest{}
		}
		r.WebSocket.URL = a.wWSURL
		r.WebSocket.Headers = cloneKV(a.headers)
		r.WebSocket.InitialMessage = a.wWSInitial
	case model.ProtocolGRPC:
		if r.GRPC == nil {
			r.GRPC = &model.GRPCRequest{Plaintext: true}
		}
		r.GRPC.Target = a.wTarget
		r.GRPC.Service = a.wService
		r.GRPC.Method = a.wGRPCMethod
		r.GRPC.JSONBody = a.wGRPCBody
		r.GRPC.Metadata = cloneKV(a.metadata)
	case model.ProtocolMCP:
		if r.MCP == nil {
			r.MCP = &model.MCPRequest{}
		}
		if a.wTransport == 0 {
			r.MCP.Transport = model.MCPStdio
			r.MCP.Command = a.wCommand
			var args []string
			for _, part := range strings.Fields(a.wArgs) {
				args = append(args, part)
			}
			r.MCP.Args = args
			r.MCP.Env = cloneKV(a.headers)
		} else {
			r.MCP.Transport = model.MCPStreamableHTTP
			r.MCP.URL = a.wMCPURL
			r.MCP.Headers = cloneKV(a.headers)
		}
		r.MCP.Method = a.wMCPMethod
		r.MCP.Params = a.wMCPParams
	}
}

func (a *App) saveActive() {
	a.syncToActive()
	if err := a.st.SaveRequest(a.active); err != nil {
		a.status = err.Error()
		return
	}
	a.reloadRequests()
	a.status = "Saved " + a.active.Name
}

func (a *App) deleteActive() {
	if a.active == nil {
		return
	}
	if err := a.st.DeleteRequest(a.active.ID); err != nil {
		a.status = err.Error()
		return
	}
	a.active = nil
	a.resp = nil
	a.reloadRequests()
	a.status = "Request deleted"
}

func (a *App) send() {
	if a.active == nil {
		return
	}
	a.syncToActive()
	req := *a.active
	vars := a.activeVariables()
	a.running = true
	a.status = "Sending " + string(req.Protocol) + " request..."
	go func() {
		resp, err := a.eng.Execute(&req, vars)
		if a.win == nil {
			return
		}
		a.win.Update(func() {
			a.running = false
			a.resp = resp
			if err != nil {
				a.status = "Request failed: " + err.Error()
			} else {
				a.status = "Request completed"
			}
			// Persist to history.
			snapshot, _ := json.Marshal(req)
			_ = a.st.AddHistory(&model.HistoryEntry{
				RequestID: req.ID, Name: req.Name, Protocol: req.Protocol,
				Status: resp.Status, Duration: resp.Duration, Snapshot: string(snapshot),
			})
			_ = a.st.SaveRequest(&req)
			a.reload()
			a.reloadRequests()
		})
	}()
}

func (a *App) activeVariables() []model.KeyValue {
	if a.activeEnvI >= 0 && a.activeEnvI < len(a.envs) {
		return a.envs[a.activeEnvI].Variables
	}
	return nil
}

func (a *App) clearHistory() {
	if err := a.st.ClearHistory(); err != nil {
		a.status = err.Error()
		return
	}
	a.history = nil
	a.status = "History cleared"
}

func (a *App) saveEnvironment() {
	if strings.TrimSpace(a.envName) == "" {
		a.status = "Environment name is required"
		return
	}
	idx := a.activeEnvI
	if idx < 0 || idx >= len(a.envs) {
		a.envs = append(a.envs, model.Environment{ID: fmt.Sprintf("env_%d", nowNano())})
		idx = len(a.envs) - 1
		a.activeEnvI = idx
	}
	a.envs[idx].Name = a.envName
	if err := a.st.SaveEnvironment(&a.envs[idx]); err != nil {
		a.status = err.Error()
		return
	}
	a.reload()
	a.status = "Saved environment " + a.envName
}

func (a *App) importSpec() {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Title:   "Import OpenAPI / Swagger spec",
		Filters: []mygo.FileFilter{{Name: "API specs", Extensions: []string{"json", "yaml", "yml"}}},
	})
	if err != nil || len(paths) == 0 {
		return
	}
	data, err := os.ReadFile(paths[0])
	if err != nil {
		a.importStatus = err.Error()
		a.status = "Import failed: " + err.Error()
		return
	}
	res, err := importer.Import(a.st, data, "")
	if err != nil {
		a.importStatus = err.Error()
		a.status = "Import failed: " + err.Error()
		return
	}
	a.reload()
	a.selectedCollID = res.Collection.ID
	a.reloadRequests()
	a.status = fmt.Sprintf("Imported %d requests from %s", len(res.Requests), res.Collection.Name)
	a.tab = 0
}

func nowNano() int64 { return time.Now().UnixNano() }
