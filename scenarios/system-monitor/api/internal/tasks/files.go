package tasks

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/api-core/folders"
	"github.com/vrooli/api-core/folders/carrier"
	"github.com/vrooli/api-core/nodereach"
	"github.com/vrooli/vrooli/packages/capacity/kinds"
	"github.com/vrooli/vrooli/packages/capacity/schedule"
	tasksv1 "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/tasks"
	artifactsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/artifacts"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Folders carries a folder to another computer and back. Every call that
// starts something takes a key, and never starts it twice.
type Folders interface {
	Send(ctx context.Context, key, nodeID, here, there string, ifThere folders.IfThere) (*artifactsv1.FolderTransfer, error)
	Return(ctx context.Context, r carrier.Return) (*artifactsv1.FolderTransfer, error)
	StartReturn(ctx context.Context, id string) (*artifactsv1.FolderTransfer, error)
	ChangeReturn(ctx context.Context, id string, leaveAt time.Time, standby string, expectBytes int64) (*artifactsv1.FolderTransfer, error)
	Status(ctx context.Context, id string) (*artifactsv1.FolderTransfer, error)
	Cancel(ctx context.Context, id string) (*artifactsv1.FolderTransfer, error)
	RemoveSent(ctx context.Context, id string) (*artifactsv1.FolderTransfer, error)
}

const (
	filesNone      = "none"
	filesSending   = "sending"
	filesSent      = "sent"
	filesReturning = "returning"
	filesHome      = "home"
	filesWaiting   = "waiting"
	filesFailed    = "failed"

	// ahead is how early a repeating task's folder is sent, at least. Earlier
	// would send a folder that still changes before its round.
	ahead = time.Hour
	// copyStays is how long a run's folder stays on its computer after its files
	// are home and checked.
	copyStays = 7 * 24 * time.Hour
	// endingsAge is how old the end times of rented computers may be.
	endingsAge = 30 * time.Second
)

// folder is the state of one run's files.
type folder struct {
	RunID, TaskID, NodeID string
	State, Reason, Where  string
	Dir, ReturnPath       string
	SendID, ReturnID      string
	LeaveAt               time.Time
	Standby               string
	Called, Open          bool
	// GoesAt is when the folder on that computer is removed. Asked means that
	// Bridge was told to.
	GoesAt time.Time
	Asked  bool
}

func wantsFiles(spec *tasksv1.TaskSpec) bool {
	return spec.GetFiles().GetSendPath() != "" || spec.GetFiles().GetReturnPath() != ""
}

// checkFiles refuses folders that could never travel, and measures the one
// that is sent.
func (s *Service) checkFiles(ctx context.Context, spec *tasksv1.TaskSpec) error {
	files := spec.GetFiles()
	if files == nil {
		return nil
	}
	files.State, files.Place, files.SendBytes = "", "", 0
	if !wantsFiles(spec) {
		return nil
	}
	if s.folders == nil {
		return cannot("folders cannot be sent from this computer. Use files that are already on the other one")
	}
	for _, path := range []string{files.SendPath, files.ReturnPath} {
		if path != "" && !filepath.IsAbs(path) {
			return invalid("%s is not the full path of a folder on this computer", path)
		}
	}
	if spec.AlwaysOn && files.ReturnPath != "" {
		return invalid("something that runs all the time never brings files back")
	}
	if files.SendPath == "" {
		return nil
	}
	if info, err := os.Stat(files.SendPath); err != nil || !info.IsDir() {
		return invalid("there is no folder %s on this computer", files.SendPath)
	}
	bytes, err := folders.Measure(ctx, files.SendPath)
	if err != nil {
		return invalid("the folder %s cannot be read: %v", files.SendPath, err)
	}
	files.SendBytes = bytes
	return nil
}

// filesBefore gets a run's folder to its computer. The run may start once
// ready is true, in dir. A *Refusal means the folder will never get there.
// The caller holds the task's lock.
func (s *Service) filesBefore(ctx context.Context, t *task, r *run) (dir string, ready bool, err error) {
	files := t.Spec.GetFiles()
	if !wantsFiles(t.Spec) {
		return "", true, nil
	}
	if r.Place.Local {
		// The folder is here already, and what the task makes stays in it.
		if dir = files.GetSendPath(); dir == "" {
			dir = files.GetReturnPath()
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return "", false, &Refusal{Detail: "the folder " + dir + " could not be made: " + err.Error()}
			}
		}
		return dir, true, nil
	}
	if s.folders == nil {
		return "", false, &Refusal{Detail: "folders cannot be sent from this computer"}
	}
	if t.repeats() && r.Start != string(schedule.StartNow) && r.Round.Sub(s.now()) > max(ahead, 2*carrier.Takes(files.GetSendBytes())) {
		return "", false, nil
	}
	f, err := s.db.folder(ctx, r.ID)
	if err != nil && !errors.Is(err, errNotFound) {
		return "", false, err
	}
	if err == nil && f.Dir != "" {
		return f.Dir, true, nil
	}
	here := files.GetSendPath()
	if here == "" {
		// A task that only brings something back still needs a folder there.
		if here, err = emptyFolder(); err != nil {
			return "", false, err
		}
	}
	moved, err := s.folders.Send(ctx, "task:"+r.ID+":send", r.Place.NodeID, here, folderName(r.ID), folders.IfThereRefuse)
	if err != nil {
		return "", false, carried(err)
	}
	f = &folder{RunID: r.ID, TaskID: t.ID, NodeID: r.Place.NodeID, State: filesSending, ReturnPath: files.GetReturnPath(), SendID: moved.GetId(), Open: true}
	switch moved.GetState() {
	case carrier.Sent:
		f.State, f.Dir = filesSent, moved.GetTherePath()
	case carrier.Failed:
		f.State, f.Reason, f.Open = filesFailed, because(moved), false
	}
	if err := s.db.putFolder(ctx, f); err != nil {
		return "", false, err
	}
	if f.State == filesFailed {
		return "", false, &Refusal{Detail: "its files could not be sent: " + f.Reason}
	}
	return f.Dir, f.State == filesSent, nil
}

func folderName(runID string) string { return "task-" + runID }

// name is what the folder is called on its computer. It can be older than its
// run, which then goes on in the folder of the one before.
func (f *folder) name() string {
	if f.Dir == "" {
		return folderName(f.RunID)
	}
	return f.Dir[strings.LastIndexAny(f.Dir, `/\`)+1:]
}

// emptyFolder is always the same one, because a repeated send names it again.
func emptyFolder() (string, error) {
	base, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(base, "vrooli-system-monitor", "empty-folder")
	return dir, os.MkdirAll(dir, 0o700)
}

// carried turns a final no from Bridge into a refusal. Anything else is asked
// again next turn.
func carried(err error) error {
	var failed *nodereach.Error
	if errors.As(err, &failed) && failed.Final {
		return &Refusal{Detail: "its files could not be sent: " + failed.Detail}
	}
	return err
}

func because(t *artifactsv1.FolderTransfer) string {
	reason := strings.ReplaceAll(t.GetReason(), "_", " ")
	if t.GetReasonDetail() != "" {
		reason += " (" + t.GetReasonDetail() + ")"
	}
	return reason
}

// turnFiles brings folders home. It outlives their runs, which are settled as
// soon as the work is done.
func (s *Service) turnFiles(ctx context.Context) {
	if s.folders == nil {
		return
	}
	s.removeCopies(ctx)
	open, err := s.db.openFolders(ctx)
	if err != nil {
		warn("task folders could not be read", err)
		return
	}
	if len(open) == 0 {
		return
	}
	ends := s.endings(ctx)
	var wg sync.WaitGroup
	// The folders of one task share its lock, so they take turns.
	byTask := map[string][]*folder{}
	for _, f := range open {
		byTask[f.TaskID] = append(byTask[f.TaskID], f)
	}
	for _, list := range byTask {
		wg.Go(func() {
			for _, f := range list {
				if err := s.turnFolder(ctx, f, ends); err != nil {
					warn("a task's files did not move on", err, "task", f.TaskID)
				}
			}
		})
	}
	wg.Wait()
}

func (s *Service) turnFolder(ctx context.Context, seen *folder, ends endings) error {
	mu := s.lock(seen.TaskID)
	if !mu.TryLock() {
		return nil
	}
	defer mu.Unlock()
	f, err := s.db.folder(ctx, seen.RunID)
	if err != nil || !f.Open {
		return err
	}
	runs, err := s.db.runsWhere(ctx, `id = ?`, f.RunID)
	if err != nil {
		return err
	}
	over := len(runs) == 0 || runs[0].Phase == settled
	used := len(runs) == 1 && runs[0].began()
	if over && len(runs) == 1 && !used {
		if used, err = s.interrupted(ctx, runs[0]); err != nil {
			return err
		}
	}
	switch {
	case len(runs) == 1 && runs[0].Phase == waiting:
		return nil // Its folder is still on the way there.
	case over && !used:
		return s.dropFolder(ctx, f)
	case f.ReturnPath == "":
		f.Open = false
		return s.db.putFolder(ctx, f)
	}
	if len(runs) == 1 && !f.Called {
		// Its files are in the image, and come home once it is back.
		if rests, err := s.resting(ctx, runs[0].Place); err != nil || rests {
			return err
		}
	}
	moved, err := s.bringBack(ctx, f, ends, over)
	if err != nil || moved == nil {
		return err
	}
	f.ReturnID = moved.GetId()
	return s.db.putFolder(ctx, follow(f, moved, over, s.now()))
}

// bringBack gives the next order for a return, or reads how it goes.
func (s *Service) bringBack(ctx context.Context, f *folder, ends endings, over bool) (*artifactsv1.FolderTransfer, error) {
	back := carrier.Return{Key: "task:" + f.RunID + ":" + f.NodeID + ":return", NodeID: f.NodeID, There: f.name(), Here: f.ReturnPath, IfThere: folders.IfThereKeepBoth}
	end := ends.at[f.NodeID]
	standby := ends.standby
	if standby == f.NodeID {
		standby = ""
	}
	switch {
	case f.ReturnID == "" && !over && end.IsZero():
		return nil, nil // That computer stays, so the files can wait for the end.
	case f.ReturnID == "":
		if !over {
			// The computer has to know this while it can still be told: this
			// one may be off when the time comes.
			back.LeaveAt, back.Standby = carrier.LeaveBy(end, 0), standby
			f.LeaveAt, f.Standby = back.LeaveAt, standby
		}
		f.Called = over
		return s.folders.Return(ctx, back)
	case over && !f.Called:
		moved, err := s.folders.StartReturn(ctx, f.ReturnID)
		f.Called = err == nil
		return moved, err
	}
	moved, err := s.folders.Status(ctx, f.ReturnID)
	if err != nil || over || end.IsZero() || moved.GetReason() != "prepared" {
		return moved, err
	}
	leave := carrier.LeaveBy(end, moved.GetBytes())
	if d := leave.Sub(f.LeaveAt); d.Abs() < time.Minute && f.Standby == standby {
		return moved, nil
	}
	if moved, err = s.folders.ChangeReturn(ctx, f.ReturnID, leave, standby, 0); err == nil {
		f.LeaveAt, f.Standby = leave, standby
	}
	return moved, err
}

// follow keeps what a return's state means for the task.
func follow(f *folder, moved *artifactsv1.FolderTransfer, over bool, now time.Time) *folder {
	f.Where, f.Reason = moved.GetPlaceName(), because(moved)
	switch state := moved.GetState(); {
	case state == carrier.Home:
		f.State, f.Where, f.Reason, f.Open = filesHome, "", "", false
		f.GoesAt = now.Add(copyStays)
	case state == carrier.Failed:
		f.State, f.Open = filesFailed, false
	case moved.GetReason() == "prepared" && !over:
		f.State, f.Where, f.Reason = filesSent, "", ""
	case state == carrier.Waiting:
		f.State = filesWaiting
	default:
		f.State = filesReturning
	}
	return f
}

// dropFolder forgets a folder that nothing ran in.
func (s *Service) dropFolder(ctx context.Context, f *folder) error {
	for _, id := range []string{f.SendID, f.ReturnID} {
		if id == "" {
			continue
		}
		if _, err := s.folders.Cancel(ctx, id); err != nil {
			var failed *nodereach.Error
			if !errors.As(err, &failed) || !failed.Final {
				return err
			}
		}
	}
	f.State, f.Reason, f.Open, f.GoesAt = filesNone, "", false, s.now()
	return s.db.putFolder(ctx, f)
}

// removeCopies takes the folders made for runs away from their computers: a
// while after their files are home, and at once when a run never ran. A folder
// whose files did not come home stays, because it may hold the only ones.
func (s *Service) removeCopies(ctx context.Context) {
	left, err := s.db.foldersLeft(ctx, s.now())
	if err != nil {
		warn("the folders left on other computers could not be read", err)
		return
	}
	for _, f := range left {
		if err := s.removeCopy(ctx, f); err != nil {
			warn("a task's folder was not removed from its computer", err, "task", f.TaskID)
		}
	}
}

func (s *Service) removeCopy(ctx context.Context, seen *folder) error {
	mu := s.lock(seen.TaskID)
	if !mu.TryLock() {
		return nil
	}
	defer mu.Unlock()
	f, err := s.db.folder(ctx, seen.RunID)
	if err != nil || f.Open || f.Asked {
		return err
	}
	if f.State == filesHome {
		repeats, err := s.stillRepeats(ctx, f.TaskID)
		if err != nil {
			return err
		}
		last, err := s.lastHome(ctx, f)
		switch {
		case err != nil:
			return err
		case repeats && last:
			// Its time came, and it is the newest there is. It stays until a
			// newer one is home, or the task stops repeating.
			if f.GoesAt.IsZero() {
				return nil
			}
			f.GoesAt = time.Time{}
			return s.db.putFolder(ctx, f)
		case !repeats && f.GoesAt.IsZero():
			// It was kept only because the task repeated. A person is told
			// before it goes.
			f.GoesAt = s.now().Add(copyStays)
			return s.db.putFolder(ctx, f)
		}
	}
	sent, err := s.folders.Status(ctx, f.SendID)
	if err == nil {
		if sent.GetState() != carrier.Sent && sent.GetState() != carrier.Failed {
			return nil // It was called off and has not come to rest yet.
		}
		_, err = s.folders.RemoveSent(ctx, f.SendID)
	}
	var failed *nodereach.Error
	if err != nil && (!errors.As(err, &failed) || !failed.Final) {
		return err
	}
	f.Asked = true
	return errors.Join(err, s.db.putFolder(ctx, f))
}

// lastHome says whether no later round of the same task has its files home.
func (s *Service) lastHome(ctx context.Context, f *folder) (bool, error) {
	home, err := s.db.folders(ctx, `task_id = ? AND state = ?`, f.TaskID, filesHome)
	return !slices.ContainsFunc(home, func(o *folder) bool { return roundOf(o.RunID) > roundOf(f.RunID) }), err
}

// roundOf is the number at the end of a run's id.
func roundOf(runID string) int {
	n, _ := strconv.Atoi(runID[strings.LastIndexByte(runID, '.')+1:])
	return n
}

// stillRepeats says whether more rounds of a task come.
func (s *Service) stillRepeats(ctx context.Context, taskID string) (bool, error) {
	t, err := s.db.task(ctx, taskID)
	if errors.Is(err, errNotFound) {
		return false, nil
	}
	if err != nil || !t.repeats() || t.Canceled {
		return false, err
	}
	runs, err := s.db.runsWhere(ctx, `task_id = ? AND phase <> 'settled'`, taskID)
	return len(runs) > 0, err
}

// endings says when rented computers end, and who takes files meanwhile.
type endings struct {
	at      map[string]time.Time
	standby string
	read    time.Time
}

func (s *Service) endings(ctx context.Context) endings {
	s.mu.Lock()
	last := s.ends
	s.mu.Unlock()
	if s.compute == nil || s.now().Sub(last.read) < endingsAge && !last.read.IsZero() {
		return last
	}
	list, err := s.compute.Computers(ctx, Caller{})
	if err != nil {
		return last // An old end time is better than none.
	}
	next := endings{at: map[string]time.Time{}, read: s.now()}
	for _, c := range list {
		if c.GetIsWatcher() && !c.GetThisComputer() {
			next.standby = c.GetNodeId()
		}
		end := c.GetRental().GetLatestEndAt()
		if end == nil {
			end = c.GetRental().GetEndsAt()
		}
		if c.GetNodeId() != "" && end != nil {
			next.at[c.GetNodeId()] = end.AsTime()
		}
	}
	s.mu.Lock()
	s.ends = next
	s.mu.Unlock()
	return next
}

// viewFiles says where a task's files are.
func (s *Service) viewFiles(out *tasksv1.Task, runs []*run) {
	if !wantsFiles(out.Spec) {
		return
	}
	files := out.Spec.Files
	files.State, files.CopyGoesAt = filesNone, nil
	more := out.Spec.GetRepeat().GetRule() != 0 && slices.ContainsFunc(runs, func(r *run) bool { return r.Phase != settled })
	if at, err := s.db.copiesGone(context.Background(), out.Id); err == nil && !more && !at.IsZero() {
		files.CopyGoesAt = timestamppb.New(at)
	}
	for i, r := range runs {
		if r.Place.Local && i == 0 {
			if r.Phase == settled && r.began() && files.ReturnPath != "" {
				files.State = filesHome
			}
			return
		}
		f, err := s.db.folder(context.Background(), r.ID)
		if err != nil || i > 0 && !f.Open {
			continue
		}
		// The next round has nothing to say while the last one's files travel.
		files.State, files.Place = f.State, f.Where
		if i == 0 && r.Phase == waiting && f.State == filesSending {
			out.HoldDetail = "Sending its files to " + out.ComputerName
		}
		if f.State != filesNone {
			return
		}
	}
}

// inFolder makes a relative path one in the task's folder on its computer,
// which may name paths in another way than this one.
func inFolder(dir, path string) string {
	windows := strings.Contains(dir, `\`)
	if dir == "" || strings.HasPrefix(path, "/") || windows && (strings.HasPrefix(path, `\`) || len(path) > 1 && path[1] == ':') {
		return path
	}
	path = strings.TrimPrefix(path, "./")
	if path == "" || path == "." {
		return dir
	}
	if windows {
		return strings.TrimSuffix(dir, `\`) + `\` + strings.ReplaceAll(path, "/", `\`)
	}
	return strings.TrimSuffix(dir, "/") + "/" + path
}

// inputsIn points a kind's file and folder inputs into the task's folder.
func inputsIn(dir string, spec *tasksv1.TaskSpec) map[string]string {
	kind, ok := kinds.Get(spec.GetKindId())
	if dir == "" || !ok {
		return spec.GetInputs()
	}
	out := map[string]string{}
	for id, value := range spec.GetInputs() {
		out[id] = value
	}
	for _, input := range kind.Inputs {
		if input.Type == "folder" || input.Type == "file" && out[input.ID] != "" {
			out[input.ID] = inFolder(dir, out[input.ID])
		}
	}
	return out
}

const folderColumns = `run_id, task_id, node_id, state, reason, place, dir, return_path, send_id, return_id, leave_at, standby, called, open, goes_at, removal_asked`

func (s store) folders(ctx context.Context, where string, args ...any) ([]*folder, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+folderColumns+` FROM task_files WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*folder
	for rows.Next() {
		f, leave, goes := &folder{}, int64(0), int64(0)
		if err := rows.Scan(&f.RunID, &f.TaskID, &f.NodeID, &f.State, &f.Reason, &f.Where, &f.Dir, &f.ReturnPath, &f.SendID, &f.ReturnID, &leave, &f.Standby, &f.Called, &f.Open, &goes, &f.Asked); err != nil {
			return nil, err
		}
		f.LeaveAt, f.GoesAt = moment(leave), moment(goes)
		out = append(out, f)
	}
	return out, rows.Err()
}

func (s store) folder(ctx context.Context, runID string) (*folder, error) {
	list, err := s.folders(ctx, `run_id = ?`, runID)
	if err == nil && len(list) == 0 {
		err = errNotFound
	}
	if err != nil {
		return nil, err
	}
	return list[0], nil
}

func (s store) openFolders(ctx context.Context) ([]*folder, error) {
	return s.folders(ctx, `open = 1`)
}

// foldersLeft are the ones on other computers whose time has come, or has not
// been decided.
func (s store) foldersLeft(ctx context.Context, now time.Time) ([]*folder, error) {
	return s.folders(ctx, `open = 0 AND removal_asked = 0 AND send_id <> '' AND goes_at <= ? AND (state = '`+filesHome+`' OR state = '`+filesNone+`' AND goes_at > 0)`, unix(now))
}

// copiesGone is when the last folder a task's files came home from goes.
func (s store) copiesGone(ctx context.Context, taskID string) (time.Time, error) {
	var at int64
	err := s.db.QueryRowContext(ctx, `SELECT COALESCE(MAX(goes_at), 0) FROM task_files WHERE task_id = ? AND state = '`+filesHome+`' AND open = 0 AND removal_asked = 0`, taskID).Scan(&at)
	return moment(at), err
}

func (s store) putFolder(ctx context.Context, f *folder) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO task_files (`+folderColumns+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(run_id) DO UPDATE SET state=excluded.state, reason=excluded.reason, place=excluded.place, dir=excluded.dir, send_id=excluded.send_id,
		return_id=excluded.return_id, leave_at=excluded.leave_at, standby=excluded.standby, called=excluded.called, open=excluded.open,
		goes_at=excluded.goes_at, removal_asked=excluded.removal_asked`,
		f.RunID, f.TaskID, f.NodeID, f.State, f.Reason, f.Where, f.Dir, f.ReturnPath, f.SendID, f.ReturnID, unix(f.LeaveAt), f.Standby, f.Called, f.Open, unix(f.GoesAt), f.Asked)
	return err
}
