package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/progress"
	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/dustin/go-humanize"
	"github.com/lrstanley/go-ytdlp"
)

var app *tea.Program

var (
	fileStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("211"))
	titleStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("93"))
	doneStyle    = lipgloss.NewStyle().Margin(1, 2)
	errorStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("196")).SetString("✗")
	successStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("42")).SetString("✓")
	etaStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("240"))
	sizeStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("240"))
)

type model struct {
	audioOnly bool
	dateFrom  *string // "YYYYMMDD"

	urls []string

	spinner  spinner.Model
	progress progress.Model

	width  int
	height int

	lastProgress ytdlp.ProgressUpdate
	done         bool
}

type MsgToolsVerified struct {
	Resolved []*ytdlp.ResolvedInstall
	Error    error
}

type MsgProgress struct {
	Progress ytdlp.ProgressUpdate
}

type MsgFinished struct {
	Result *ytdlp.Result
	Err    error
}

func initialModel() model {
	// dateFrom := "20250608"
	m := model{
		urls: []string{
			"https://www.youtube.com/@Bushwackerhistory/videos",
		},
		dateFrom:  nil, // &dateFrom
		audioOnly: true,

		spinner: spinner.New(),
		progress: progress.New(
			progress.WithDefaultGradient(),
			progress.WithWidth(40),
		),
	}

	m.spinner.Style = lipgloss.NewStyle().Foreground(lipgloss.Color("63"))
	return m
}

func (m model) Init() tea.Cmd {
	return tea.Batch(
		func() tea.Msg {
			resolved, err := ytdlp.InstallAll(context.TODO())
			if err != nil {
				return MsgToolsVerified{Resolved: resolved, Error: err}
			}
			return MsgToolsVerified{Resolved: resolved}
		},
		m.spinner.Tick,
	)
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {

	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+c", "q":
			return m, tea.Quit
		}

	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height

	case MsgToolsVerified:
		if msg.Error != nil {
			return m, tea.Sequence(
				tea.Printf("%s check binary err: %s", errorStyle, msg.Error),
				tea.Quit,
			)
		}

		var cmds []tea.Cmd
		for _, r := range msg.Resolved {
			cmds = append(cmds, tea.Printf(
				"%s %s, v: %s, fromCache: %t",
				successStyle,
				r.Executable,
				r.Version,
				r.FromCache,
			))
		}

		return m, tea.Sequence(append(cmds, m.startDownload)...)

	case MsgProgress:
		m.lastProgress = msg.Progress
		cmds := []tea.Cmd{m.progress.SetPercent(msg.Progress.Percent() / 100)}

		if m.lastProgress.Status == ytdlp.ProgressStatusFinished {
			cmds = append(cmds, tea.Printf(
				"%s downloaded %s (%s)",
				successStyle,
				fileStyle.Render(*m.lastProgress.Info.WebpageURL),
				titleStyle.Render(*m.lastProgress.Info.Filename),
			))
		}
		if m.lastProgress.Status == ytdlp.ProgressStatusError {
			cmds = append(cmds, tea.Printf(
				"%s error downloading: %s",
				errorStyle,
				*m.lastProgress.Info.URL,
			))
		}
		return m, tea.Sequence(cmds...)

	case MsgFinished:
		m.done = true
		if msg.Err != nil {
			return m, tea.Sequence(
				tea.Printf("%s error downloading urls: %s", errorStyle, msg.Err),
				tea.Quit,
			)
		}
		return m, tea.Quit
	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd
	case progress.FrameMsg:
		newModel, cmd := m.progress.Update(msg)
		if newModel, ok := newModel.(progress.Model); ok {
			m.progress = newModel
		}
		return m, cmd
	}

	return m, nil
}

func (m model) View() string {
	if m.lastProgress.Status == "" {
		return doneStyle.Render(m.spinner.View() + " fetching url info...\n")
	}

	if m.done {
		return doneStyle.Render(fmt.Sprintf("downloaded %d urls.\n", len(m.urls)))
	}

	spin := m.spinner.View()
	status := string(m.lastProgress.Status)
	prog := m.progress.View()
	eta := m.lastProgress.ETA().Round(time.Second).String()
	eta = "[eta: " + etaStyle.MarginLeft(max(0, 4-len(eta))).Render(eta) + "]"
	size := "[size: " + sizeStyle.Render(humanize.Bytes(uint64(m.lastProgress.TotalBytes))) + "]"

	cellsAvail := max(0, m.width-lipgloss.Width(spin+" "+status+" "+prog+" "+eta+" "+size))

	file := fileStyle.MaxWidth(cellsAvail).Render(m.lastProgress.Filename)

	cellsRemaining := max(0, cellsAvail-lipgloss.Width(file))
	gap := strings.Repeat(" ", cellsRemaining)

	// " <spinner> <status> <file> <GAP> <progress> [eta: <eta>] [size: <size>]"
	return spin + " " + status + " " + file + gap + prog + " " + eta + " " + size
}

func (m model) startDownload() tea.Msg {
	dl := ytdlp.New()

	dl = dl.ProgressFunc(100*time.Millisecond, func(prog ytdlp.ProgressUpdate) {
		app.Send(MsgProgress{Progress: prog})
	})

	if m.dateFrom != nil {
		dl = dl.DateAfter(*m.dateFrom)
	}

	if m.audioOnly {
		dl = dl.ExtractAudio().AudioFormat("mp3")
	} else {
		dl = dl.FormatSort("res,ext:mp4:m4a").RecodeVideo("mp4")
	}

	dl = dl.Output("./output/%(timestamp)s - %(title)s.%(ext)s")
	// dl = dl.LimitRate("5M")

	result, err := dl.Run(context.TODO(), m.urls...)
	return MsgFinished{Result: result, Err: err}
}

func main() {
	app = tea.NewProgram(initialModel())
	if _, err := app.Run(); err != nil {
		fmt.Printf("Error: %v", err)
		os.Exit(1)
	}
}
