//go:build windows

package desktop

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"time"
	"unsafe"

	"github.com/go-ole/go-ole"
	"github.com/go-ole/go-ole/oleutil"
	"golang.org/x/sys/windows"
)

var (
	procShellExecute = windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteW")
	appCatalogSlot   = make(chan struct{}, 1)
)

func nativeApps(ctx context.Context) ([]desktopApp, error) {
	select {
	case appCatalogSlot <- struct{}{}:
	default:
		// shortcut: a stalled Windows catalog blocks later searches; isolate it in a helper if this occurs.
		return nil, errors.New("a previous application search is still running")
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	type result struct {
		apps []desktopApp
		err  error
	}
	done := make(chan result, 1)
	go func() {
		defer func() { <-appCatalogSlot }()
		apps, err := readWindowsApps(ctx)
		done <- result{apps, err}
	}()
	select {
	case r := <-done:
		return r.apps, r.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func readWindowsApps(ctx context.Context) ([]desktopApp, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := ole.CoInitializeEx(0, ole.COINIT_APARTMENTTHREADED); err != nil {
		return nil, fmt.Errorf("initialize Windows application catalog: %w", err)
	}
	defer ole.CoUninitialize()
	object, err := oleutil.CreateObject("Shell.Application")
	if err != nil {
		return nil, err
	}
	defer object.Release()
	shell, err := object.QueryInterface(ole.IID_IDispatch)
	if err != nil {
		return nil, err
	}
	defer shell.Release()
	folder, err := oleutil.CallMethod(shell, "NameSpace", "shell:AppsFolder")
	if err != nil {
		return nil, err
	}
	defer folder.Clear()
	if folder.ToIDispatch() == nil {
		return nil, errors.New("Windows application catalog is unavailable")
	}
	items, err := oleutil.CallMethod(folder.ToIDispatch(), "Items")
	if err != nil {
		return nil, err
	}
	defer items.Clear()
	if items.ToIDispatch() == nil {
		return nil, errors.New("Windows application catalog is empty")
	}
	count, err := oleutil.GetProperty(items.ToIDispatch(), "Count")
	if err != nil {
		return nil, err
	}
	n := int(count.Val)
	count.Clear()
	if n < 0 || n > 10000 {
		return nil, errors.New("Windows application catalog is too large")
	}
	apps := make([]desktopApp, 0, n)
	for i := 0; i < n; i++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		item, err := oleutil.CallMethod(items.ToIDispatch(), "Item", i)
		if err != nil || item == nil {
			continue
		}
		if dispatch := item.ToIDispatch(); dispatch != nil {
			name, nameErr := oleutil.GetProperty(dispatch, "Name")
			path, pathErr := oleutil.GetProperty(dispatch, "Path")
			if nameErr == nil && pathErr == nil {
				apps = append(apps, desktopApp{Name: name.ToString(), AppID: path.ToString()})
			}
			if name != nil {
				name.Clear()
			}
			if path != nil {
				path.Clear()
			}
		}
		item.Clear()
	}
	return apps, nil
}

func nativeLaunchApp(ctx context.Context, id string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	target, err := windows.UTF16PtrFromString(`shell:AppsFolder\` + id)
	if err != nil {
		return errors.New("invalid Windows application identity")
	}
	result, _, _ := procShellExecute.Call(0, 0, uintptr(unsafe.Pointer(target)), 0, 0, 1)
	if result <= 32 {
		return fmt.Errorf("Windows could not open this application (shell error %d)", result)
	}
	return nil
}
