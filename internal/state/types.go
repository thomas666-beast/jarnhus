package state

import "time"

const SchemaVersion = 1

type State struct {
	SchemaVersion int              `json:"schema_version"`
	Jails         map[string]*Jail `json:"jails"`
}

type Jail struct {
	Name         string               `json:"name"`
	Release      string               `json:"release"`
	Dataset      string               `json:"dataset,omitempty"`
	Network      Network              `json:"network"`
	Mounts       []Mount              `json:"mounts,omitempty"`
	Packages     map[string]string    `json:"packages,omitempty"`
	AppliedSteps map[string]string    `json:"applied_steps,omitempty"`
	Snapshots    []Snapshot           `json:"snapshots,omitempty"`
	LastUpdate   map[string]time.Time `json:"last_update,omitempty"`
	LastFailure  *Failure             `json:"last_failure,omitempty"`
	Created      time.Time            `json:"created"`
	Storage      string               `json:"storage,omitempty"`
}

type Network struct {
	Mode          string    `json:"mode"`
	Bridge        string    `json:"bridge,omitempty"`
	Interface     string    `json:"interface,omitempty"`
	Epair         string    `json:"epair,omitempty"`
	IP            string    `json:"ip,omitempty"`
	Gateway       string    `json:"gateway,omitempty"`
	NAT           bool      `json:"nat,omitempty"`
	LoopbackFirst bool      `json:"loopback_first,omitempty"`
	Ports         []PortFwd `json:"ports,omitempty"`
	Loopback      string    `json:"loopback,omitempty"`
}

type PortFwd struct {
	Host int `json:"host"`
	Jail int `json:"jail"`
}

type Mount struct {
	Host string `json:"host"`
	Jail string `json:"jail"`
	Mode string `json:"mode"`
}

type Snapshot struct {
	Tag     string    `json:"tag"`
	Reason  string    `json:"reason"`
	Created time.Time `json:"created"`
}

type Failure struct {
	StepID     string    `json:"step_id"`
	Scenario   string    `json:"scenario,omitempty"`
	Command    []string  `json:"command"`
	ExitCode   int       `json:"exit_code"`
	StderrPath string    `json:"stderr_path,omitempty"`
	Time       time.Time `json:"time"`
}
