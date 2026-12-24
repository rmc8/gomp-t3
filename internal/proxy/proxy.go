package proxy

import (
	"bufio"
	"io"
	"regexp"
	"strings"
	"sync"

	"github.com/rmc8/gomp-t3/internal/commands"
	"github.com/rmc8/gomp-t3/internal/doctor"
	"github.com/rmc8/gomp-t3/internal/modelcatalog"
	"github.com/rmc8/gomp-t3/internal/notices"
	"github.com/rmc8/gomp-t3/internal/settlement"
	"github.com/rmc8/gomp-t3/internal/subagent"
	"github.com/rmc8/gomp-t3/internal/version"
)

var (
	promptDetectRe         = regexp.MustCompile(`"type":\s*"prompt"`)
	abortAndPromptDetectRe = regexp.MustCompile(`"type":\s*"abort_and_prompt"`)
)

// WriteCloser is the child stdin boundary.
type WriteCloser interface {
	io.Writer
	Close() error
}

// Options configures a proxy pipeline.
type Options struct {
	ClientIn          io.Reader
	ClientOut         io.Writer
	ChildIn           WriteCloser
	ChildOut          io.Reader
	SettlementTracker *settlement.SettlementTracker
	Doctor            *doctor.ContractDoctor
	ModelManager      *modelcatalog.ModelCatalogManager
	SubagentBridge    *subagent.SubagentBridge
	CommandBridge     *commands.CommandBridge
	OmpPath           string
	ShimVersion       string
}

// Pipeline is the bidirectional stdio proxy pipeline.
type Pipeline struct {
	mu            sync.Mutex
	clientIn      io.Reader
	clientOut     *syncWriter
	childIn       WriteCloser
	childOut      io.Reader
	settlement    *settlement.SettlementTracker
	doctor        *doctor.ContractDoctor
	models        *modelcatalog.ModelCatalogManager
	subagents     *subagent.SubagentBridge
	commandBridge *commands.CommandBridge
	ompPath       string
	holdOpen      *notices.HoldOpenTracker

	subagentSubscriptionSent bool
	clientEOFHandled         bool
	stopped                  bool
}

type syncWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (s *syncWriter) WriteString(str string) {
	s.mu.Lock()
	_, _ = io.WriteString(s.w, str)
	s.mu.Unlock()
}

func (P *Pipeline) writeClient(line string) {
	P.clientOut.WriteString(line)
}

func (P *Pipeline) writeChild(line string) {
	_, _ = P.childIn.Write([]byte(line))
}

// NewPipeline wires the proxy pipeline.
func NewPipeline(options Options) *Pipeline {
	shimVersion := options.ShimVersion
	if shimVersion == "" {
		shimVersion = version.Version
	}
	doc := options.Doctor
	if doc == nil {
		doc = doctor.New(doctor.DoctorOptions{ShimVersion: shimVersion})
	}
	models := options.ModelManager
	if models == nil {
		models = modelcatalog.New(func(err error) { doc.ReportDiscoveryFailure(err) })
	}
	subagents := options.SubagentBridge
	if subagents == nil {
		subagents = subagent.New()
	}
	commandBridge := options.CommandBridge
	if commandBridge == nil {
		commandBridge = commands.NewCommandBridge("", 0)
	}
	settlementTracker := options.SettlementTracker
	if settlementTracker == nil {
		settlementTracker = settlement.New()
	}
	ompPath := options.OmpPath
	if ompPath == "" {
		ompPath = "omp"
	}

	p := &Pipeline{
		clientIn:      options.ClientIn,
		clientOut:     &syncWriter{w: options.ClientOut},
		childIn:       options.ChildIn,
		childOut:      options.ChildOut,
		settlement:    settlementTracker,
		doctor:        doc,
		models:        models,
		subagents:     subagents,
		commandBridge: commandBridge,
		ompPath:       ompPath,
	}
	p.holdOpen = notices.NewHoldOpenTracker(func(line string) { p.writeClient(line) })

	doc.OnSynth = func(line string) { p.writeClient(line) }
	doc.OnNotice = func(line string) { p.writeClient(line) }

	settlementTracker.PendingSubagents = func() int { return subagents.PendingCount() }
	settlementTracker.OnHoldOpen = func(info notices.HoldOpenInfo) {
		p.holdOpen.Tick(&info)
		p.requestSubagentRefresh()
	}
	settlementTracker.OnAbort = func() {
		toClient, toOmp := subagents.AbortSweep()
		for _, line := range toClient {
			p.writeClient(line)
		}
		for _, line := range toOmp {
			p.writeChild(line)
		}
	}
	subagents.OnOmpLine = func(line string) { p.writeChild(line) }
	return p
}

func (P *Pipeline) requestSubagentRefresh() {
	line := P.subagents.RefreshRequest()
	if line != "" {
		P.writeChild(line)
	}
}

// Start begins reading both sides.
func (P *Pipeline) Start() {
	go P.readClient()
	go P.readChild()
}

func (P *Pipeline) readClient() {
	reader := bufio.NewReader(P.clientIn)
	for {
		line, err := reader.ReadString('\n')
		if len(line) > 0 {
			raw := strings.TrimSuffix(line, "\n")
			raw = strings.TrimSuffix(raw, "\r")
			P.handleUpstream(raw)
		}
		if err != nil {
			P.mu.Lock()
			if !P.clientEOFHandled {
				P.clientEOFHandled = true
				_ = P.childIn.Close()
			}
			P.mu.Unlock()
			return
		}
	}
}

func (P *Pipeline) readChild() {
	reader := bufio.NewReader(P.childOut)
	for {
		line, err := reader.ReadString('\n')
		if len(line) > 0 {
			raw := strings.TrimSuffix(line, "\n")
			raw = strings.TrimSuffix(raw, "\r")
			P.handleDownstream(raw)
		}
		if err != nil {
			return
		}
	}
}
