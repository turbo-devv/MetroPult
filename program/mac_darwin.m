#import <AppKit/AppKit.h>
#import <ApplicationServices/ApplicationServices.h>
#import <CoreMedia/CoreMedia.h>
#import <ScreenCaptureKit/ScreenCaptureKit.h>
#import <WebKit/WebKit.h>
#include "mac_darwin.h"
#include <pthread.h>
#include <sys/sysctl.h>

extern void goQuit(void);

static pthread_mutex_t mu = PTHREAD_MUTEX_INITIALIZER;
static CVPixelBufferRef newest;
static uint64_t number;
static bool dead;
static char errText[512];
static SCStream *stream;
static id sink;
static CGWindowID windowID;
static CGSize streamSize;
static dispatch_queue_t queue;
static dispatch_source_t watch;

static void fail(NSError *e) {
	pthread_mutex_lock(&mu);
	strlcpy(errText, e ? e.localizedDescription.UTF8String : "", sizeof errText);
	pthread_mutex_unlock(&mu);
}

@interface Sink : NSObject <SCStreamOutput, SCStreamDelegate>
@end
@implementation Sink
- (void)stream:(SCStream *)s didOutputSampleBuffer:(CMSampleBufferRef)b ofType:(SCStreamOutputType)type {
	if (type != SCStreamOutputTypeScreen || !CMSampleBufferIsValid(b)) return;
	CVPixelBufferRef p = CMSampleBufferGetImageBuffer(b);
	if (!p) return;   // an idle frame has no picture
	CVPixelBufferRetain(p);
	pthread_mutex_lock(&mu);
	CVPixelBufferRef old = newest;
	newest = p;
	number++;
	pthread_mutex_unlock(&mu);
	if (old) CVPixelBufferRelease(old);
}
- (void)stream:(SCStream *)s didStopWithError:(NSError *)e {
	fail(e);
	pthread_mutex_lock(&mu);
	dead = true;
	pthread_mutex_unlock(&mu);
}
@end

void mac_begin(void) { @autoreleasepool { [NSApplication sharedApplication]; } }
bool cap_allowed(void) { return CGPreflightScreenCaptureAccess(); }
void cap_ask(void) { CGRequestScreenCaptureAccess(); }
const char *cap_error(void) {
	static char copy[512];
	pthread_mutex_lock(&mu);
	memcpy(copy, errText, sizeof copy);
	pthread_mutex_unlock(&mu);
	return copy;
}

static SCWindow *findWindow(int pid, NSError **err) {
	__block SCShareableContent *content = nil;
	__block NSError *e = nil;
	dispatch_semaphore_t done = dispatch_semaphore_create(0);
	[SCShareableContent getShareableContentExcludingDesktopWindows:YES onScreenWindowsOnly:NO completionHandler:^(SCShareableContent *c, NSError *x) {
		content = c;
		e = x;
		dispatch_semaphore_signal(done);
	}];
	if (dispatch_semaphore_wait(done, dispatch_time(DISPATCH_TIME_NOW, 5 * NSEC_PER_SEC))) return nil;
	if (err) *err = e;
	NSMutableArray<SCWindow *> *found = [NSMutableArray new];
	for (SCWindow *w in content.windows) {
		if (w.windowLayer != 0 || w.owningApplication.processID != pid) continue;
		if (w.frame.size.width < 200 || w.frame.size.height < 150) continue;
		[found addObject:w];
	}
	double (^score)(SCWindow *) = ^(SCWindow *w) { return w.frame.size.width * w.frame.size.height + (w.isOnScreen ? 1e9 : 0); };
	[found sortUsingComparator:^NSComparisonResult(SCWindow *a, SCWindow *b) { return score(a) > score(b) ? NSOrderedAscending : score(a) < score(b) ? NSOrderedDescending : NSOrderedSame; }];
	return found.firstObject;
}

static SCStreamConfiguration *configFor(SCContentFilter *f, CGSize size) {
	SCStreamConfiguration *c = [SCStreamConfiguration new];
	double k = f.pointPixelScale > 0 ? f.pointPixelScale : 1;
	c.width = (size_t)(size.width * k);
	c.height = (size_t)(size.height * k);
	c.pixelFormat = kCVPixelFormatType_32BGRA;
	c.colorSpaceName = kCGColorSpaceSRGB;
	c.minimumFrameInterval = CMTimeMake(1, 40);
	c.queueDepth = 4;
	c.showsCursor = NO;
	c.ignoreShadowsSingleWindow = YES;
	c.scalesToFit = NO;
	return c;
}

int cap_open(int pid) {
	@autoreleasepool {
		if (!CGPreflightScreenCaptureAccess()) return 2;
		cap_close();
		NSError *err = nil;
		SCWindow *w = findWindow(pid, &err);
		if (err) { fail(err); return 3; }
		if (!w) return 1;
		windowID = w.windowID;
		streamSize = w.frame.size;
		SCContentFilter *f = [[SCContentFilter alloc] initWithDesktopIndependentWindow:w];
		Sink *s = [Sink new];
		SCStream *st = [[SCStream alloc] initWithFilter:f configuration:configFor(f, streamSize) delegate:s];
		if (!queue) queue = dispatch_queue_create("metropult.capture", DISPATCH_QUEUE_SERIAL);
		if (![st addStreamOutput:s type:SCStreamOutputTypeScreen sampleHandlerQueue:queue error:&err]) { fail(err); return 3; }
		__block NSError *e = nil;
		dispatch_semaphore_t done = dispatch_semaphore_create(0);
		[st startCaptureWithCompletionHandler:^(NSError *x) { e = x; dispatch_semaphore_signal(done); }];
		if (dispatch_semaphore_wait(done, dispatch_time(DISPATCH_TIME_NOW, 5 * NSEC_PER_SEC)) || e) {
			fail(e ? e : [NSError errorWithDomain:@"MetroPult" code:1 userInfo:@{NSLocalizedDescriptionKey : @"macOS не ответила, пробую снова"}]);
			[st stopCaptureWithCompletionHandler:^(NSError *x) {}];
			return 3;
		}
		pthread_mutex_lock(&mu);
		dead = false;
		pthread_mutex_unlock(&mu);
		stream = st;
		sink = s;
		// the picture follows the size of the window
		dispatch_source_t t = dispatch_source_create(DISPATCH_SOURCE_TYPE_TIMER, 0, 0, dispatch_get_global_queue(QOS_CLASS_UTILITY, 0));
		dispatch_source_set_timer(t, dispatch_time(DISPATCH_TIME_NOW, NSEC_PER_SEC), NSEC_PER_SEC, NSEC_PER_SEC / 10);
		dispatch_source_set_event_handler(t, ^{
			@autoreleasepool {
				NSArray *l = CFBridgingRelease(CGWindowListCopyWindowInfo(kCGWindowListOptionIncludingWindow, windowID));
				CGRect r;
				if (l.count == 0) {
					pthread_mutex_lock(&mu);
					dead = true;
					strlcpy(errText, "window closed", sizeof errText);
					pthread_mutex_unlock(&mu);
					return;
				}
				if (!CGRectMakeWithDictionaryRepresentation((__bridge CFDictionaryRef)l[0][(id)kCGWindowBounds], &r)) return;
				if (CGSizeEqualToSize(r.size, streamSize) || r.size.width < 50) return;
				streamSize = r.size;
				[st updateConfiguration:configFor(f, r.size) completionHandler:^(NSError *x) {}];
			}
		});
		dispatch_resume(t);
		watch = t;
		return 0;
	}
}

int cap_grab(int x, int y, int w, int h, uint64_t *seq, void **out, int *ow, int *oh) {
	pthread_mutex_lock(&mu);
	if (dead) { pthread_mutex_unlock(&mu); return -1; }
	if (!newest || number == *seq) { pthread_mutex_unlock(&mu); return 0; }
	CVPixelBufferRef p = CVPixelBufferRetain(newest);
	*seq = number;
	pthread_mutex_unlock(&mu);
	CVPixelBufferLockBaseAddress(p, kCVPixelBufferLock_ReadOnly);
	int W = (int)CVPixelBufferGetWidth(p), H = (int)CVPixelBufferGetHeight(p);
	size_t stride = CVPixelBufferGetBytesPerRow(p);
	const char *base = CVPixelBufferGetBaseAddress(p);
	if (w == 0) { x = y = 0; w = W; h = H; }
	char *b = calloc((size_t)w * h, 4);
	for (int r = 0; r < h && y + r < H; r++)
		if (x < W) memcpy(b + (size_t)r * w * 4, base + (y + r) * stride + (size_t)x * 4, (size_t)(x + w > W ? W - x : w) * 4);
	CVPixelBufferUnlockBaseAddress(p, kCVPixelBufferLock_ReadOnly);
	CVPixelBufferRelease(p);
	*out = b;
	*ow = w;
	*oh = h;
	return 1;
}

void cap_close(void) {
	if (watch) { dispatch_source_cancel(watch); watch = nil; }
	if (stream) { [stream stopCaptureWithCompletionHandler:^(NSError *e) {}]; stream = nil; sink = nil; }
	pthread_mutex_lock(&mu);
	if (newest) CVPixelBufferRelease(newest);
	newest = NULL;
	pthread_mutex_unlock(&mu);
}

int front_pid(void) {
	@autoreleasepool { return NSWorkspace.sharedWorkspace.frontmostApplication.processIdentifier; }
}

static long long startOf(int pid) {
	struct kinfo_proc p = {0};
	size_t n = sizeof p;
	int name[] = {CTL_KERN, KERN_PROC, KERN_PROC_PID, pid};
	return sysctl(name, 4, &p, &n, NULL, 0) == 0 && n ? p.kp_proc.p_starttime.tv_sec : 0;
}

char *app_list(void) {
	@autoreleasepool {
		NSMutableDictionary<NSNumber *, NSDictionary *> *best = [NSMutableDictionary new]; // the main window of each program
		NSArray *l = CFBridgingRelease(CGWindowListCopyWindowInfo(kCGWindowListOptionAll | kCGWindowListExcludeDesktopElements, kCGNullWindowID));
		double (^score)(NSDictionary *) = ^(NSDictionary *w) {
			CGRect r = CGRectZero;
			CGRectMakeWithDictionaryRepresentation((__bridge CFDictionaryRef)w[(id)kCGWindowBounds], &r);
			if (r.size.width < 200 || r.size.height < 150) return 0.0;
			return r.size.width * r.size.height + ([w[(id)kCGWindowIsOnscreen] boolValue] ? 1e9 : 0);
		};
		for (NSDictionary *w in l) {
			if ([w[(id)kCGWindowLayer] intValue] != 0 || score(w) == 0) continue;
			NSNumber *pid = w[(id)kCGWindowOwnerPID];
			if (!best[pid] || score(w) > score(best[pid])) best[pid] = w;
		}
		NSMutableString *out = [NSMutableString new];
		for (NSNumber *pid in [best.allKeys sortedArrayUsingSelector:@selector(compare:)]) {
			NSRunningApplication *a = [NSRunningApplication runningApplicationWithProcessIdentifier:pid.intValue];
			NSString *b = a.bundleIdentifier.lowercaseString;
			bool studio = [b isEqual:@"com.roblox.robloxstudio"];
			if (!studio && ![b isEqual:@"com.roblox.robloxplayer"]) continue;
			NSString *title = best[pid][(id)kCGWindowName] ?: @"";
			title = [[title componentsSeparatedByCharactersInSet:NSCharacterSet.controlCharacterSet] componentsJoinedByString:@" "];
			[out appendFormat:@"%@\t%d\t%lld\t%@\n", pid, studio, startOf(pid.intValue), title];
		}
		return strdup(out.UTF8String);
	}
}

bool keys_allowed(void) { return AXIsProcessTrusted(); }
void keys_ask(void) {
	AXIsProcessTrustedWithOptions((__bridge CFDictionaryRef) @{(__bridge id)kAXTrustedCheckOptionPrompt : @YES});
}
int key_send(uint16_t code, bool down) {
	CGEventRef e = CGEventCreateKeyboardEvent(NULL, code, down);
	if (!e) return 1;
	CGEventFlags f = 0;
	if (code >= 123 && code <= 126) f = kCGEventFlagMaskNumericPad | kCGEventFlagMaskSecondaryFn;
	else if (code >= 82 && code <= 92) f = kCGEventFlagMaskNumericPad;
	CGEventSetFlags(e, f);
	CGEventPost(kCGHIDEventTap, e);
	CFRelease(e);
	return 0;
}

@interface App : NSObject <NSApplicationDelegate, NSWindowDelegate, WKUIDelegate>
@end
@implementation App
- (void)applicationWillTerminate:(NSNotification *)n { goQuit(); }
- (BOOL)applicationShouldTerminateAfterLastWindowClosed:(NSApplication *)a { return YES; }
- (void)webView:(WKWebView *)v runJavaScriptAlertPanelWithMessage:(NSString *)m initiatedByFrame:(WKFrameInfo *)f completionHandler:(void (^)(void))done {
	NSAlert *a = [NSAlert new];
	a.messageText = m;
	[a runModal];
	done();
}
@end

void window_run(const char *url) {
	@autoreleasepool {
		NSApplication *app = NSApplication.sharedApplication;
		app.activationPolicy = NSApplicationActivationPolicyRegular;
		static App *d;
		d = [App new];
		app.delegate = d;
		NSMenu *bar = [NSMenu new];
		NSMenuItem *m = [NSMenuItem new], *ed = [NSMenuItem new];
		[bar addItem:m];
		[bar addItem:ed];
		NSMenu *sub = [NSMenu new];
		[sub addItemWithTitle:@"Скрыть MetroPult" action:@selector(hide:) keyEquivalent:@"h"];
		[sub addItemWithTitle:@"Завершить MetroPult" action:@selector(terminate:) keyEquivalent:@"q"];
		m.submenu = sub;
		NSMenu *e = [[NSMenu alloc] initWithTitle:@"Правка"];
		[e addItemWithTitle:@"Вырезать" action:@selector(cut:) keyEquivalent:@"x"];
		[e addItemWithTitle:@"Копировать" action:@selector(copy:) keyEquivalent:@"c"];
		[e addItemWithTitle:@"Вставить" action:@selector(paste:) keyEquivalent:@"v"];
		[e addItemWithTitle:@"Выбрать все" action:@selector(selectAll:) keyEquivalent:@"a"];
		ed.submenu = e;
		app.mainMenu = bar;
		static NSWindow *w;
		w = [[NSWindow alloc] initWithContentRect:NSMakeRect(0, 0, 1080, 760)
			styleMask:NSWindowStyleMaskTitled | NSWindowStyleMaskClosable | NSWindowStyleMaskMiniaturizable | NSWindowStyleMaskResizable
			backing:NSBackingStoreBuffered defer:NO];
		w.title = @"MetroPult";
		w.minSize = NSMakeSize(720, 480);
		w.releasedWhenClosed = NO;
		WKWebView *v = [[WKWebView alloc] initWithFrame:w.contentView.bounds configuration:[WKWebViewConfiguration new]];
		v.UIDelegate = d;
		w.contentView = v;
		[v loadRequest:[NSURLRequest requestWithURL:[NSURL URLWithString:[NSString stringWithUTF8String:url]]]];
		[w center];
		[w makeKeyAndOrderFront:nil];
		[app activateIgnoringOtherApps:YES];
		[app run];
	}
}
