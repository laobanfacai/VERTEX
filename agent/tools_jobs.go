package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	actool "wsartex/norma/tool"
)

// StopTaskJobs terminates verified job processes before task files are removed or
// the manager shuts down. It refuses to signal a PID whose command no longer
// matches the persisted task job record.
func StopTaskJobs(workRoot string, taskID int64) error {
	dir := filepath.Join(workRoot, "tasks", fmt.Sprint(taskID), "shared", "jobs")
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	var errs []string
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			errs = append(errs, err.Error())
			continue
		}
		var j taskJob
		if json.Unmarshal(b, &j) != nil || j.PID <= 0 || sanitizeTaskJob(j.Name) != j.Name {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, j.Name+".rc")); err == nil {
			continue
		}
		if err := stopVerifiedJob(j); err != nil && !errors.Is(err, errJobAlreadyGone) {
			errs = append(errs, j.Name+": "+err.Error())
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("stop task jobs: %s", strings.Join(errs, "; "))
	}
	return nil
}

// errJobAlreadyGone means the recorded PID is not running the recorded command
// anymore: the process exited (and the PID is free or was reused by something
// else). There is nothing of ours to kill, so this is success for stop/delete,
// not a failure — refusing to kill a PID we can't prove is ours is the safe
// outcome, not an error that should block task deletion.
var errJobAlreadyGone = errors.New("job process already gone")

// stopVerifiedJob kills the job's process only when /proc confirms the live PID
// is still running the command we recorded. If the PID is gone or has been
// reused by an unrelated process, it reports errJobAlreadyGone so callers can
// treat the job as already stopped instead of erroring out.
func stopVerifiedJob(j taskJob) error {
	cmdline, err := os.ReadFile(filepath.Join("/proc", fmt.Sprint(j.PID), "cmdline"))
	if err != nil || !strings.Contains(string(cmdline), j.Command) {
		return errJobAlreadyGone
	}
	p, err := os.FindProcess(j.PID)
	if err != nil {
		return err
	}
	return p.Kill()
}

type taskJob struct {
	Name     string `json:"name"`
	PID      int    `json:"pid"`
	Command  string `json:"command"`
	Started  string `json:"started"`
	IntentID int64  `json:"intent_id,omitempty"`
}

func sanitizeTaskJob(name string) string {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 48 {
		return ""
	}
	for _, r := range name {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			return ""
		}
	}
	return name
}

func (t *ToolSet) jobsDir() string {
	if t.taskID <= 0 || strings.TrimSpace(t.workRoot) == "" {
		return ""
	}
	dir := filepath.Join(t.workRoot, "tasks", fmt.Sprint(t.taskID), "shared", "jobs")
	if os.MkdirAll(dir, 0700) != nil {
		return ""
	}
	return dir
}

func (t *ToolSet) jobStart() actool.CoreTool {
	return writeTool("job_start", "在本任务工作目录启动一个经工具审查的后台命令；进程跨意图继续，输出与退出码保存在 tasks/<id>/shared/jobs。仅用于确有长时间运行需要的任务。命令与发起意图会留在任务目录。",
		obj(map[string]any{"name": str("作业名，只允许字母数字、-、_"), "command": str("要执行的非交互 Bash 命令")}, "name", "command"),
		func(_ context.Context, in json.RawMessage) (actool.Result, error) {
			var a struct {
				Name    string `json:"name"`
				Command string `json:"command"`
			}
			if err := json.Unmarshal(in, &a); err != nil {
				return actool.Errorf(err.Error()), nil
			}
			name := sanitizeTaskJob(a.Name)
			if name == "" || name != strings.TrimSpace(a.Name) {
				return actool.Errorf("name 格式无效"), nil
			}
			if strings.TrimSpace(a.Command) == "" {
				return actool.Errorf("command 不能为空"), nil
			}
			dir := t.jobsDir()
			if dir == "" {
				return actool.Errorf("任务共享目录不可用"), nil
			}
			metaPath, logPath, rcPath := filepath.Join(dir, name+".json"), filepath.Join(dir, name+".log"), filepath.Join(dir, name+".rc")
			if _, err := os.Stat(metaPath); err == nil {
				if _, done := os.Stat(rcPath); done != nil {
					return actool.Errorf("同名作业仍在运行；先查看状态或停止后再替换"), nil
				}
			}
			lf, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
			if err != nil {
				return actool.Errorf("创建日志失败: " + err.Error()), nil
			}
			_ = os.Remove(rcPath)
			_, _ = fmt.Fprintf(lf, "\n=== started %s intent=%d ===\n", time.Now().UTC().Format(time.RFC3339), t.ownerNode)
			cmd := exec.Command("bash", "-lc", a.Command)
			cmd.Dir = filepath.Dir(dir)
			cmd.Stdout, cmd.Stderr = lf, lf
			if err = cmd.Start(); err != nil {
				_ = lf.Close()
				return actool.Errorf("启动失败: " + err.Error()), nil
			}
			job := taskJob{Name: name, PID: cmd.Process.Pid, Command: a.Command, Started: time.Now().UTC().Format(time.RFC3339), IntentID: t.ownerNode}
			data, _ := json.Marshal(job)
			if err = os.WriteFile(metaPath, data, 0600); err != nil {
				_ = cmd.Process.Kill()
				_ = lf.Close()
				return actool.Errorf("保存作业记录失败: " + err.Error()), nil
			}
			go func() {
				waitErr := cmd.Wait()
				_ = lf.Close()
				code := 0
				if waitErr != nil {
					code = 1
					if e, ok := waitErr.(*exec.ExitError); ok {
						code = e.ExitCode()
					}
				}
				_ = os.WriteFile(rcPath, []byte(fmt.Sprint(code)), 0600)
			}()
			return jsonResult(map[string]any{"name": name, "pid": job.PID, "started": job.Started, "log": logPath, "note": "后台作业已启动；使用 job_status/job_output 查看，并在不再需要时调用 job_stop。"})
		})
}

func (t *ToolSet) jobStatus() actool.CoreTool {
	return readTool("job_status", "查看本任务后台作业状态。", obj(map[string]any{"name": str("作业名")}, "name"), func(_ context.Context, in json.RawMessage) (actool.Result, error) {
		var a struct {
			Name string `json:"name"`
		}
		_ = json.Unmarshal(in, &a)
		name := sanitizeTaskJob(a.Name)
		if name == "" {
			return actool.Errorf("name 格式无效"), nil
		}
		dir := t.jobsDir()
		if dir == "" {
			return actool.Errorf("任务共享目录不可用"), nil
		}
		if _, err := os.Stat(filepath.Join(dir, name+".rc")); err == nil {
			return actool.Text("job already finished"), nil
		}
		b, err := os.ReadFile(filepath.Join(dir, name+".json"))
		if err != nil {
			return actool.Errorf("作业不存在"), nil
		}
		var j taskJob
		if json.Unmarshal(b, &j) != nil {
			return actool.Errorf("作业记录损坏"), nil
		}
		state, code := "running", -1
		if b, e := os.ReadFile(filepath.Join(dir, name+".rc")); e == nil {
			state = "finished"
			fmt.Sscanf(strings.TrimSpace(string(b)), "%d", &code)
			if code != 0 {
				state = "failed"
			}
		}
		return jsonResult(map[string]any{"name": name, "state": state, "exit_code": code, "pid": j.PID, "started": j.Started, "intent_id": j.IntentID})
	})
}

func (t *ToolSet) jobOutput() actool.CoreTool {
	return readTool("job_output", "读取本任务后台作业日志尾部。", obj(map[string]any{"name": str("作业名"), "lines": intp("尾部行数，默认 100，最多 500")}, "name"), func(_ context.Context, in json.RawMessage) (actool.Result, error) {
		var a struct {
			Name  string `json:"name"`
			Lines int    `json:"lines"`
		}
		_ = json.Unmarshal(in, &a)
		name := sanitizeTaskJob(a.Name)
		if name == "" {
			return actool.Errorf("name 格式无效"), nil
		}
		dir := t.jobsDir()
		if dir == "" {
			return actool.Errorf("任务共享目录不可用"), nil
		}
		limit := a.Lines
		if limit <= 0 {
			limit = 100
		}
		if limit > 500 {
			limit = 500
		}
		b, err := os.ReadFile(filepath.Join(dir, name+".log"))
		if err != nil {
			return actool.Errorf("日志不存在"), nil
		}
		lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
		if len(lines) > limit {
			lines = lines[len(lines)-limit:]
		}
		return jsonResult(map[string]any{"name": name, "output": strings.Join(lines, "\n"), "lines": len(lines)})
	})
}

func (t *ToolSet) jobStop() actool.CoreTool {
	return writeTool("job_stop", "停止本任务后台作业的 Bash 进程。", obj(map[string]any{"name": str("作业名")}, "name"), func(_ context.Context, in json.RawMessage) (actool.Result, error) {
		var a struct {
			Name string `json:"name"`
		}
		_ = json.Unmarshal(in, &a)
		name := sanitizeTaskJob(a.Name)
		if name == "" {
			return actool.Errorf("name 格式无效"), nil
		}
		dir := t.jobsDir()
		if dir == "" {
			return actool.Errorf("任务共享目录不可用"), nil
		}
		b, err := os.ReadFile(filepath.Join(dir, name+".json"))
		if err != nil {
			return actool.Errorf("作业不存在"), nil
		}
		var j taskJob
		if json.Unmarshal(b, &j) != nil || j.PID <= 0 {
			return actool.Errorf("作业记录损坏"), nil
		}
		if _, err := os.Stat(filepath.Join(dir, name+".rc")); err == nil {
			return actool.Text("job already finished"), nil
		}
		if err := stopVerifiedJob(j); err != nil {
			if errors.Is(err, errJobAlreadyGone) {
				return actool.Text("job already stopped"), nil
			}
			return actool.Errorf("停止失败: " + err.Error()), nil
		}
		return actool.Text("job stopped"), nil
	})
}
