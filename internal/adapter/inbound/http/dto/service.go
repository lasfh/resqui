package dto

import (
	"time"

	"github.com/lasfh/resqui/internal/domain/service"
)

// ServicePreset é a representação JSON HTTP de uma predefinição de serviço em contêiner.
type ServicePreset struct {
	ID              string        `json:"id"`
	Name            string        `json:"name"`
	Image           string        `json:"image"`
	ImageSizeMB     int           `json:"imageSizeMB"`
	Command         []string      `json:"command,omitempty"`
	Port            int           `json:"port"`
	Env             []ServiceEnv  `json:"env,omitempty"`
	MemoryMiB       int           `json:"memoryMiB"`
	Manifests       []string      `json:"manifests,omitempty"`
	Install         []string      `json:"install,omitempty"`
	Files           []ServiceFile `json:"files,omitempty"`
	ReadyTimeoutSec int           `json:"readyTimeoutSec"`
}

func ServicePresetsFromDomain(src []service.ServicePreset) []ServicePreset {
	if src == nil {
		return nil
	}
	out := make([]ServicePreset, len(src))
	for i, p := range src {
		var env []ServiceEnv
		if p.Env != nil {
			env = make([]ServiceEnv, len(p.Env))
			for j, e := range p.Env {
				env[j] = ServiceEnv{Name: e.Name, Value: e.Value, Secret: e.Secret}
			}
		}
		var files []ServiceFile
		if p.Files != nil {
			files = make([]ServiceFile, len(p.Files))
			for j, f := range p.Files {
				files[j] = ServiceFile{Path: f.Path, Content: f.Content, Executable: f.Executable, Size: f.Size}
			}
		}
		out[i] = ServicePreset{
			ID: p.ID, Name: p.Name, Image: p.Image, ImageSizeMB: p.ImageSizeMB,
			Command: p.Command, Port: p.Port, Env: env, MemoryMiB: p.MemoryMiB,
			Manifests: p.Manifests, Install: p.Install, Files: files,
			ReadyTimeoutSec: p.ReadyTimeoutSec,
		}
	}
	return out
}

// ServiceImageInfo é a representação JSON HTTP dos metadados de imagem inspecionada.
type ServiceImageInfo struct {
	Present      bool     `json:"present"`
	ID           string   `json:"id,omitempty"`
	Os           string   `json:"os,omitempty"`
	Arch         string   `json:"arch,omitempty"`
	Emulated     bool     `json:"emulated,omitempty"`
	Entrypoint   []string `json:"entrypoint,omitempty"`
	Cmd          []string `json:"cmd,omitempty"`
	ExposedPorts []int    `json:"exposedPorts,omitempty"`
	User         string   `json:"user,omitempty"`
	Workdir      string   `json:"workdir,omitempty"`
	Size         int64    `json:"size,omitempty"`
}

func ServiceImageInfoFromDomain(info service.ServiceImageInfo) ServiceImageInfo {
	return ServiceImageInfo{
		Present: info.Present, ID: info.ID, Os: info.Os, Arch: info.Arch,
		Emulated: info.Emulated, Entrypoint: info.Entrypoint, Cmd: info.Cmd,
		ExposedPorts: info.ExposedPorts, User: info.User, Workdir: info.Workdir, Size: info.Size,
	}
}

// ServiceStatus é a representação JSON HTTP do estado em execução de um serviço em contêiner.
type ServiceStatus struct {
	ServiceID string    `json:"serviceId"`
	State     string    `json:"state"`
	Reason    string    `json:"reason,omitempty"`
	Detail    string    `json:"detail,omitempty"`
	ExitCode  *int      `json:"exitCode,omitempty"`
	Image     string    `json:"image,omitempty"`
	Emulated  bool      `json:"emulated,omitempty"`
	ReadyMs   int64     `json:"readyMs,omitempty"`
	Engine    string    `json:"engine,omitempty"`
	Since     time.Time `json:"since"`
}

func ServiceStatusFromDomain(s service.ServiceStatus) ServiceStatus {
	return ServiceStatus{
		ServiceID: s.ServiceID, State: s.State, Reason: s.Reason, Detail: s.Detail,
		ExitCode: s.ExitCode, Image: s.Image, Emulated: s.Emulated,
		ReadyMs: s.ReadyMs, Engine: s.Engine, Since: s.Since,
	}
}

// ServiceLogLine é a representação JSON HTTP de uma linha do console de serviço em contêiner.
type ServiceLogLine struct {
	Seq  uint64    `json:"seq"`
	T    time.Time `json:"t"`
	Src  string    `json:"src"`
	Text string    `json:"text"`
}

func ServiceLogLineFromDomain(l service.ServiceLogLine) ServiceLogLine {
	return ServiceLogLine{Seq: l.Seq, T: l.T, Src: l.Src, Text: l.Text}
}

// ServiceEnv é a representação JSON HTTP de uma variável de ambiente de serviço em contêiner.
type ServiceEnv struct {
	Name   string `json:"name"`
	Value  string `json:"value"`
	Secret bool   `json:"secret,omitempty"`
}

// ServiceFile é a representação JSON HTTP de um arquivo-fonte de serviço em contêiner.
type ServiceFile struct {
	Path       string `json:"path"`
	Content    string `json:"content"`
	Executable bool   `json:"executable,omitempty"`
	Size       int    `json:"size,omitempty"`
}

// MockService é a representação JSON HTTP de um serviço mock em contêiner.
type MockService struct {
	ID                 string        `json:"id"`
	CollectionID       string        `json:"collectionId"`
	Name               string        `json:"name"`
	Enabled            bool          `json:"enabled"`
	Approved           bool          `json:"approved"`
	Position           int           `json:"position"`
	Mode               string        `json:"mode"`
	Preset             string        `json:"preset,omitempty"`
	Image              string        `json:"image"`
	Dockerfile         string        `json:"dockerfile,omitempty"`
	Install            []string      `json:"install,omitempty"`
	Command            []string      `json:"command,omitempty"`
	OverrideEntrypoint bool          `json:"overrideEntrypoint,omitempty"`
	Port               int           `json:"port"`
	PathPrefix         string        `json:"pathPrefix"`
	StripPrefix        bool          `json:"stripPrefix,omitempty"`
	CORS               string        `json:"cors"`
	Workdir            string        `json:"workdir"`
	Env                []ServiceEnv  `json:"env,omitempty"`
	BuildNetwork       string        `json:"buildNetwork"`
	User               string        `json:"user,omitempty"`
	MemoryMiB          int           `json:"memoryMiB"`
	CPUs               float64       `json:"cpus"`
	ReadyTimeoutSec    int           `json:"readyTimeoutSec"`
	Files              []ServiceFile `json:"files,omitempty"`
	AITargets          []string      `json:"aiTargets,omitempty"`
	CreatedAt          Timestamp     `json:"createdAt"`
	UpdatedAt          Timestamp     `json:"updatedAt"`
}

func MockServiceFromDomain(s *service.MockService) *MockService {
	if s == nil {
		return nil
	}
	var env []ServiceEnv
	if s.Env != nil {
		env = make([]ServiceEnv, len(s.Env))
		for i, e := range s.Env {
			env[i] = ServiceEnv{Name: e.Name, Value: e.Value, Secret: e.Secret}
		}
	}
	var files []ServiceFile
	if s.Files != nil {
		files = make([]ServiceFile, len(s.Files))
		for i, f := range s.Files {
			files[i] = ServiceFile{Path: f.Path, Content: f.Content, Executable: f.Executable, Size: f.Size}
		}
	}
	return &MockService{
		ID: s.ID, CollectionID: s.CollectionID, Name: s.Name, Enabled: s.Enabled,
		Approved: s.Approved, Position: s.Position, Mode: s.Mode, Preset: s.Preset,
		Image: s.Image, Dockerfile: s.Dockerfile, Install: s.Install, Command: s.Command,
		OverrideEntrypoint: s.OverrideEntrypoint, Port: s.Port, PathPrefix: s.PathPrefix,
		StripPrefix: s.StripPrefix, CORS: s.CORS, Workdir: s.Workdir, Env: env,
		BuildNetwork: s.BuildNetwork, User: s.User,
		MemoryMiB: s.MemoryMiB, CPUs: s.CPUs, ReadyTimeoutSec: s.ReadyTimeoutSec,
		Files: files, AITargets: s.AITargets, CreatedAt: s.CreatedAt, UpdatedAt: s.UpdatedAt,
	}
}

func MockServiceToDomain(s MockService) service.MockService {
	var env []service.ServiceEnv
	if s.Env != nil {
		env = make([]service.ServiceEnv, len(s.Env))
		for i, e := range s.Env {
			env[i] = service.ServiceEnv{Name: e.Name, Value: e.Value, Secret: e.Secret}
		}
	}
	var files []service.ServiceFile
	if s.Files != nil {
		files = make([]service.ServiceFile, len(s.Files))
		for i, f := range s.Files {
			files[i] = service.ServiceFile{Path: f.Path, Content: f.Content, Executable: f.Executable, Size: f.Size}
		}
	}
	return service.MockService{
		ID: s.ID, CollectionID: s.CollectionID, Name: s.Name, Enabled: s.Enabled,
		Approved: s.Approved, Position: s.Position, Mode: s.Mode, Preset: s.Preset,
		Image: s.Image, Dockerfile: s.Dockerfile, Install: s.Install, Command: s.Command,
		OverrideEntrypoint: s.OverrideEntrypoint, Port: s.Port, PathPrefix: s.PathPrefix,
		StripPrefix: s.StripPrefix, CORS: s.CORS, Workdir: s.Workdir, Env: env,
		BuildNetwork: s.BuildNetwork, User: s.User,
		MemoryMiB: s.MemoryMiB, CPUs: s.CPUs, ReadyTimeoutSec: s.ReadyTimeoutSec,
		Files: files, AITargets: s.AITargets, CreatedAt: s.CreatedAt, UpdatedAt: s.UpdatedAt,
	}
}
