package cgroupv2

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/loxchi-s/code-test-lab/tools/ollama-autopatcher/internal/resourcecontrol"
)

var errFakeHandleClosed = errors.New("fake handle closed")

type fakeLaunchTarget struct {
	fd int
	closed atomic.Bool
}
func (f *fakeLaunchTarget) FileDescriptor() int { if f.closed.Load() { return -1 }; return f.fd }
func (f *fakeLaunchTarget) Close() error { f.closed.Store(true); return nil }

type fakeGroupHandle struct {
	mu sync.RWMutex
	closed bool
	controls map[string][]byte
	closeCount int
	launch *fakeLaunchTarget
}
func newFakeGroup() *fakeGroupHandle { return &fakeGroupHandle{controls: map[string][]byte{"cpu.max":[]byte("1000 10000")},launch:&fakeLaunchTarget{fd:42}} }
func (f *fakeGroupHandle) ReadControl(name string)([]byte,error) {
	f.mu.RLock(); defer f.mu.RUnlock()
	if f.closed { return nil,errFakeHandleClosed }
	b,ok:=f.controls[name]; if !ok { return nil,errors.New("missing control") }; return append([]byte(nil),b...),nil
}
func (f *fakeGroupHandle) WriteControl(name string,data []byte)error{
	f.mu.Lock(); defer f.mu.Unlock(); if f.closed{return errFakeHandleClosed}; f.controls[name]=append([]byte(nil),data...);return nil
}
func (f *fakeGroupHandle) Contains(pid int)(bool,error){ f.mu.RLock();defer f.mu.RUnlock();if f.closed{return false,errFakeHandleClosed};return pid==1234,nil}
func (f *fakeGroupHandle) OpenLaunchTarget()(resourcecontrol.LaunchTarget,error){
	f.mu.RLock();defer f.mu.RUnlock();if f.closed{return nil,errFakeHandleClosed};return f.launch,nil
}
func (f *fakeGroupHandle) Remove()error{f.mu.RLock();defer f.mu.RUnlock();if f.closed{return errFakeHandleClosed};return nil}
func (f *fakeGroupHandle) Close()error{f.mu.Lock();defer f.mu.Unlock();if !f.closed{f.closed=true;f.closeCount++};return nil}
var _ GroupHandle = (*fakeGroupHandle)(nil)

type fakeRootHandle struct { mu sync.RWMutex; closed bool; closeCount int; group *fakeGroupHandle }
func newFakeRoot()*fakeRootHandle{return &fakeRootHandle{group:newFakeGroup()}}
func (f *fakeRootHandle) ReadControl(name string)([]byte,error){f.mu.RLock();defer f.mu.RUnlock();if f.closed{return nil,errFakeHandleClosed};return []byte("delegated"),nil}
func (f *fakeRootHandle) CreateGroup(name string)(GroupHandle,error){f.mu.RLock();defer f.mu.RUnlock();if f.closed{return nil,errFakeHandleClosed};if name==""||name=="../bad"{return nil,errors.New("invalid name")};return f.group,nil}
func (f *fakeRootHandle) Close()error{f.mu.Lock();defer f.mu.Unlock();if !f.closed{f.closed=true;f.closeCount++};return nil}
var _ RootHandle = (*fakeRootHandle)(nil)

func TestFakeHandleClosedOperations(t *testing.T){
	g:=newFakeGroup();if _,err:=g.ReadControl("cpu.max");err!=nil{t.Fatal(err)}
	if err:=g.Close();err!=nil{t.Fatal(err)};if err:=g.Close();err!=nil{t.Fatal(err)}
	if g.closeCount!=1{t.Fatalf("close count=%d, want 1",g.closeCount)}
	if _,err:=g.ReadControl("cpu.max");!errors.Is(err,errFakeHandleClosed){t.Fatalf("read after close err=%v",err)}
	if err:=g.WriteControl("cpu.max",[]byte("x"));!errors.Is(err,errFakeHandleClosed){t.Fatalf("write after close err=%v",err)}
	if _,err:=g.Contains(1234);!errors.Is(err,errFakeHandleClosed){t.Fatalf("contains after close err=%v",err)}
	if err:=g.Remove();!errors.Is(err,errFakeHandleClosed){t.Fatalf("remove after close err=%v",err)}
}
func TestFakeRootGroupOwnershipIsIndependent(t *testing.T){
	r:=newFakeRoot();g,err:=r.CreateGroup("job");if err!=nil{t.Fatal(err)}
	if err:=r.Close();err!=nil{t.Fatal(err)}
	if _,err:=g.ReadControl("cpu.max");err!=nil{t.Fatalf("group invalidated by root close: %v",err)}
	if _,err:=r.ReadControl("cgroup.controllers");!errors.Is(err,errFakeHandleClosed){t.Fatalf("root read after close err=%v",err)}
}
func TestFakeHandleConcurrentCloseAndOperations(t *testing.T){
	g:=newFakeGroup();var wg sync.WaitGroup
	for i:=0;i<64;i++{wg.Add(1);go func(){defer wg.Done();for j:=0;j<50;j++{_,_ = g.ReadControl("cpu.max");_ = g.WriteControl("cpu.max",[]byte("value"));_,_ = g.Contains(1234)}}()}
	wg.Add(1);go func(){defer wg.Done();_ = g.Close()}();wg.Wait()
	if _,err:=g.ReadControl("cpu.max");!errors.Is(err,errFakeHandleClosed){t.Fatalf("post-close read err=%v",err)}
}
