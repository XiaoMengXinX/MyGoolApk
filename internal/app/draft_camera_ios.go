//go:build ios

package app

import (
	"sync"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
	"github.com/nsgo-dev/nsgo/core"
)

type draftCameraRect struct {
	Origin, Size struct{ X, Y float64 }
}

type appleDraftCamera struct {
	cx                             *core.NativeContext
	view, preview, session, output objc.ID
	delegate, device               objc.ID
	active, torch                  bool
}

var draftCameraNative struct {
	once                    sync.Once
	view, delegate          objc.Class
	mainQueue, captureQueue objc.ID
	async                   func(objc.ID, objc.Block)
	views                   map[objc.ID]*appleDraftCamera
	delegates               map[objc.ID]*appleDraftCamera
}

func cameraSel(name string) objc.SEL { return objc.RegisterName(name) }

func initDraftCameraNative() {
	n := &draftCameraNative
	n.views = make(map[objc.ID]*appleDraftCamera)
	n.delegates = make(map[objc.ID]*appleDraftCamera)
	lib, err := purego.Dlopen("/usr/lib/libSystem.B.dylib", purego.RTLD_NOW)
	if err != nil {
		panic(err)
	}
	main, err := purego.Dlsym(lib, "_dispatch_main_q")
	if err != nil {
		panic(err)
	}
	n.mainQueue = objc.ID(main)
	var newQueue func(string, uintptr) objc.ID
	purego.RegisterLibFunc(&newQueue, lib, "dispatch_queue_create")
	n.captureQueue = newQueue("com.lemonfish.mygoolapk.draft-camera", 0)
	purego.RegisterLibFunc(&n.async, lib, "dispatch_async")
	n.view, err = objc.RegisterClass("MGDraftCameraView", objc.GetClass("UIView"), nil, nil, []objc.MethodDef{{
		Cmd: cameraSel("layoutSubviews"), Fn: func(self objc.ID, cmd objc.SEL) {
			objc.SendSuper[objc.ID](self, cmd)
			if c := n.views[self]; c != nil {
				c.resize()
			}
		},
	}})
	if err != nil {
		panic(err)
	}
	n.delegate, err = objc.RegisterClass("MGDraftCameraDelegate", objc.GetClass("NSObject"), nil, nil, []objc.MethodDef{{
		Cmd: cameraSel("captureOutput:didOutputMetadataObjects:fromConnection:"),
		Fn: func(self objc.ID, _ objc.SEL, _, entries, _ objc.ID) {
			camera := n.delegates[self]
			if camera == nil || !camera.active {
				return
			}
			for i, count := uint(0), objc.Send[uint](entries, cameraSel("count")); i < count; i++ {
				text := entries.Send(cameraSel("objectAtIndex:"), i).Send(cameraSel("stringValue"))
				if text != 0 {
					if camera.isFrontmost() {
						camera.cx.Emit("code", objc.Send[string](text, cameraSel("UTF8String")))
					}
					return
				}
			}
		},
	}})
	if err != nil {
		panic(err)
	}
}

func newAppleDraftCamera(cx *core.NativeContext) core.NativeComponent {
	draftCameraNative.once.Do(initDraftCameraNative)
	c := &appleDraftCamera{cx: cx, view: objc.ID(draftCameraNative.view).Send(cameraSel("new"))}
	draftCameraNative.views[c.view] = c
	return c
}

func (c *appleDraftCamera) View() any           { return uintptr(c.view) }
func (c *appleDraftCamera) Command(string, any) {}

func (c *appleDraftCamera) SetProp(name string, value any) {
	on, _ := value.(bool)
	switch name {
	case "active":
		if on == c.active {
			return
		}
		c.active = on
		if on && c.session == 0 && !c.configure() {
			c.cx.Emit("cameraError", nil)
			return
		}
		if c.session != 0 {
			session := c.session
			torch := on && c.torch
			device := c.device
			dispatchDraftCapture(func() {
				if on {
					session.Send(cameraSel("startRunning"))
				}
				setAppleDraftTorch(device, torch)
				if !on {
					session.Send(cameraSel("stopRunning"))
				}
			})
		}
	case "torch":
		c.torch = on
		if c.active && c.session != 0 {
			device := c.device
			dispatchDraftCapture(func() { setAppleDraftTorch(device, on) })
		}
	}
}

func (c *appleDraftCamera) configure() bool {
	stringValue := func(text string) objc.ID {
		return objc.ID(objc.GetClass("NSString")).Send(cameraSel("stringWithUTF8String:"), text)
	}
	device := objc.ID(objc.GetClass("AVCaptureDevice")).Send(cameraSel("defaultDeviceWithMediaType:"), stringValue("vide"))
	if device == 0 {
		return false
	}
	input := objc.ID(objc.GetClass("AVCaptureDeviceInput")).Send(cameraSel("deviceInputWithDevice:error:"), device, objc.ID(0))
	session := objc.ID(objc.GetClass("AVCaptureSession")).Send(cameraSel("new"))
	output := objc.ID(objc.GetClass("AVCaptureMetadataOutput")).Send(cameraSel("new"))
	if input == 0 || !objc.Send[bool](session, cameraSel("canAddInput:"), input) || !objc.Send[bool](session, cameraSel("canAddOutput:"), output) {
		output.Send(cameraSel("release"))
		session.Send(cameraSel("release"))
		return false
	}
	session.Send(cameraSel("addInput:"), input)
	session.Send(cameraSel("addOutput:"), output)
	qrType := stringValue("org.iso.QRCode")
	available := output.Send(cameraSel("availableMetadataObjectTypes"))
	if !objc.Send[bool](available, cameraSel("containsObject:"), qrType) {
		output.Send(cameraSel("release"))
		session.Send(cameraSel("release"))
		return false
	}
	output.Send(cameraSel("setMetadataObjectTypes:"), objc.ID(objc.GetClass("NSArray")).Send(cameraSel("arrayWithObject:"), qrType))
	c.session, c.device, c.output = session, device, output
	c.delegate = objc.ID(draftCameraNative.delegate).Send(cameraSel("new"))
	draftCameraNative.delegates[c.delegate] = c
	output.Send(cameraSel("setMetadataObjectsDelegate:queue:"), c.delegate, draftCameraNative.mainQueue)
	c.preview = objc.ID(objc.GetClass("AVCaptureVideoPreviewLayer")).Send(cameraSel("layerWithSession:"), session)
	c.preview.Send(cameraSel("setVideoGravity:"), stringValue("AVLayerVideoGravityResizeAspectFill"))
	c.view.Send(cameraSel("layer")).Send(cameraSel("addSublayer:"), c.preview)
	c.resize()
	c.cx.Emit("torchAvailable", objc.Send[bool](device, cameraSel("hasTorch")))
	return true
}

func (c *appleDraftCamera) resize() {
	if c.preview != 0 {
		c.preview.Send(cameraSel("setFrame:"), objc.Send[draftCameraRect](c.view, cameraSel("bounds")))
	}
}

func (c *appleDraftCamera) isFrontmost() bool {
	top := c.view.Send(cameraSel("window")).Send(cameraSel("rootViewController"))
	for next := top.Send(cameraSel("presentedViewController")); next != 0; next = top.Send(cameraSel("presentedViewController")) {
		top = next
	}
	view := top.Send(cameraSel("viewIfLoaded"))
	return view != 0 && objc.Send[bool](c.view, cameraSel("isDescendantOfView:"), view)
}

func dispatchDraftCapture(fn func()) {
	block := objc.NewBlock(func(objc.Block) { fn() })
	draftCameraNative.async(draftCameraNative.captureQueue, block)
	block.Release()
}

func setAppleDraftTorch(device objc.ID, on bool) {
	if !objc.Send[bool](device, cameraSel("hasTorch")) ||
		!objc.Send[bool](device, cameraSel("lockForConfiguration:"), objc.ID(0)) {
		return
	}
	mode := 0
	if on {
		mode = 1
	}
	device.Send(cameraSel("setTorchMode:"), mode)
	device.Send(cameraSel("unlockForConfiguration"))
}

func (c *appleDraftCamera) Close() {
	delete(draftCameraNative.views, c.view)
	if c.session != 0 {
		delete(draftCameraNative.delegates, c.delegate)
		c.output.Send(cameraSel("setMetadataObjectsDelegate:queue:"), objc.ID(0), objc.ID(0))
		c.output.Send(cameraSel("release"))
		c.delegate.Send(cameraSel("release"))
		c.preview.Send(cameraSel("removeFromSuperlayer"))
		session, device := c.session, c.device
		dispatchDraftCapture(func() {
			setAppleDraftTorch(device, false)
			session.Send(cameraSel("stopRunning"))
			session.Send(cameraSel("release"))
		})
	}
	c.view.Send(cameraSel("release"))
}
