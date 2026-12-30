package proc_test

import (
	"os"
	"os/exec"
	"runtime"
	"testing"
	"time"

	"github.com/lx-wnk/kontor/server/internal/proc"
	"github.com/stretchr/testify/require"
)

func TestParentPID_ReportsTheSpawningProcess(t *testing.T) {
	sleeper := exec.Command("sleep", "5")
	require.NoError(t, sleeper.Start())
	t.Cleanup(func() { _ = sleeper.Process.Kill(); _ = sleeper.Wait() })

	ppid, err := proc.ParentPID(sleeper.Process.Pid)
	require.NoError(t, err)
	require.Equal(t, os.Getpid(), ppid)
}

func TestParentPID_DeadPID(t *testing.T) {
	_, err := proc.ParentPID(999999)
	require.Error(t, err)
}

func TestIsPidAlive_Self(t *testing.T) {
	require.True(t, proc.IsPidAlive(os.Getpid()))
}

func TestIsPidAlive_Zero(t *testing.T) {
	require.False(t, proc.IsPidAlive(0))
}

func TestIsPidAlive_Negative(t *testing.T) {
	require.False(t, proc.IsPidAlive(-1))
}

func TestIsPidAlive_DeadPID(t *testing.T) {
	require.False(t, proc.IsPidAlive(999999))
}

func TestIsPidAlive_BogusPID(t *testing.T) {
	require.False(t, proc.IsPidAlive(1<<30))
}

func TestStartToken_TellsProcessesApart(t *testing.T) {
	sleeper := exec.Command("sleep", "5")
	require.NoError(t, sleeper.Start())
	t.Cleanup(func() { _ = sleeper.Process.Kill(); _ = sleeper.Wait() })

	own := proc.StartToken(os.Getpid())
	require.NotEmpty(t, own)
	require.Equal(t, own, proc.StartToken(os.Getpid()), "the token must be stable")
	require.NotEqual(t, proc.StartToken(1), own)
	require.NotEmpty(t, proc.StartToken(sleeper.Process.Pid))
	require.Empty(t, proc.StartToken(1<<30))
}

func TestStartTime(t *testing.T) {
	sleeper := exec.Command("sleep", "5")
	require.NoError(t, sleeper.Start())
	t.Cleanup(func() { _ = sleeper.Process.Kill(); _ = sleeper.Wait() })

	started, err := proc.StartTime(sleeper.Process.Pid)
	require.NoError(t, err)
	require.WithinDuration(t, time.Now(), started, 5*time.Second)

	_, err = proc.StartTime(1 << 30)
	require.Error(t, err)
}

// A process that is reaped between the checks must not be called alive again.
func TestIsPidAlive_StaysFalseWhileTheProcessIsReaped(t *testing.T) {
	for range 200 {
		cmd := exec.Command("true")
		require.NoError(t, cmd.Start())
		reaped := make(chan struct{})
		go func() { _ = cmd.Wait(); close(reaped) }()
		for proc.IsPidAlive(cmd.Process.Pid) {
			runtime.Gosched()
		}
		for done := false; !done; {
			select {
			case <-reaped:
				done = true
			default:
			}
			require.False(t, proc.IsPidAlive(cmd.Process.Pid), "alive again after it was gone")
		}
	}
}
