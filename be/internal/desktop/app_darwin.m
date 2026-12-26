// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs
//
// What Wails v3 leaves out of its WKWebView on macOS: downloads, confirm(),
// and keeping the window on the dashboard. A category on its delegate class
// adds them; the Wails version is pinned because that class is internal.

#import <Cocoa/Cocoa.h>
#import <WebKit/WebKit.h>

extern void naraDownloaded(char *name);

static NSString *downloads(void) {
  NSString *dir = NSProcessInfo.processInfo.environment[@"NARA_DOWNLOAD_DIR"]; // tests
  return dir ?: NSSearchPathForDirectoriesInDomains(NSDownloadsDirectory, NSUserDomainMask, YES).firstObject;
}
char *naraDownloads(void) { return strdup(downloads().fileSystemRepresentation); }

void naraDockIcon(bool show) {
  [NSApp setActivationPolicy:show ? NSApplicationActivationPolicyRegular : NSApplicationActivationPolicyAccessory];
  if (show) [NSApp activateIgnoringOtherApps:YES];
}

static NSAlert *question(NSString *title, NSString *text, NSString *yes, NSString *no) {
  NSAlert *a = [NSAlert new];
  a.messageText = title;
  a.informativeText = text;
  [a addButtonWithTitle:yes];
  [a addButtonWithTitle:no].keyEquivalent = @"\033";
  return a;
}
bool naraAsk(const char *title, const char *text, const char *yes, const char *no) {
  [NSApp activateIgnoringOtherApps:YES];
  return [question(@(title), @(text), @(yes), @(no)) runModal] == NSAlertFirstButtonReturn;
}

@interface WebviewWindowDelegate : NSObject
@end
@interface WebviewWindowDelegate (Nara) <WKDownloadDelegate>
@end

static NSMapTable<WKDownload *, NSString *> *saving; // where each download goes

@implementation WebviewWindowDelegate (Nara)

// The window shows this computer's dashboard only (a dropped file or a stray
// link must not replace it: there is no back button).
- (void)webView:(WKWebView *)w decidePolicyForNavigationAction:(WKNavigationAction *)a decisionHandler:(void (^)(WKNavigationActionPolicy))done {
  NSURL *u = a.request.URL;
  if (a.shouldPerformDownload) return done(WKNavigationActionPolicyDownload);
  BOOL web = [@[ @"http", @"https" ] containsObject:u.scheme.lowercaseString ?: @""];
  BOOL ours = web ? [u.host isEqualToString:@"127.0.0.1"] : ![u.scheme.lowercaseString isEqualToString:@"file"];
  done(ours || !a.targetFrame.isMainFrame ? WKNavigationActionPolicyAllow : WKNavigationActionPolicyCancel);
}

- (void)webView:(WKWebView *)w decidePolicyForNavigationResponse:(WKNavigationResponse *)r decisionHandler:(void (^)(WKNavigationResponsePolicy))done {
  NSString *how = nil;
  if ([r.response isKindOfClass:NSHTTPURLResponse.class]) how = [(NSHTTPURLResponse *)r.response valueForHTTPHeaderField:@"Content-Disposition"];
  BOOL save = !r.canShowMIMEType || [how.lowercaseString hasPrefix:@"attachment"];
  done(save ? WKNavigationResponsePolicyDownload : WKNavigationResponsePolicyAllow);
}
- (void)webView:(WKWebView *)w navigationAction:(WKNavigationAction *)a didBecomeDownload:(WKDownload *)d { d.delegate = self; }
- (void)webView:(WKWebView *)w navigationResponse:(WKNavigationResponse *)r didBecomeDownload:(WKDownload *)d { d.delegate = self; }

- (void)download:(WKDownload *)d decideDestinationUsingResponse:(NSURLResponse *)r suggestedFilename:(NSString *)name completionHandler:(void (^)(NSURL *))done {
  name = name.lastPathComponent;
  NSString *path = [downloads() stringByAppendingPathComponent:name];
  for (int i = 1; [NSFileManager.defaultManager fileExistsAtPath:path]; i++) {
    NSString *n = [NSString stringWithFormat:@"%@ (%d)", name.stringByDeletingPathExtension, i];
    if (name.pathExtension.length) n = [n stringByAppendingPathExtension:name.pathExtension];
    path = [downloads() stringByAppendingPathComponent:n];
  }
  if (!saving) saving = [NSMapTable strongToStrongObjectsMapTable];
  [saving setObject:path forKey:d];
  done([NSURL fileURLWithPath:path]);
}
- (void)downloadDidFinish:(WKDownload *)d {
  naraDownloaded((char *)([saving objectForKey:d].lastPathComponent ?: @"").UTF8String);
  [saving removeObjectForKey:d];
}
- (void)download:(WKDownload *)d didFailWithError:(NSError *)e resumeData:(NSData *)x {
  NSLog(@"download failed: %@", e);
  [saving removeObjectForKey:d];
  naraDownloaded("");
}

- (void)webView:(WKWebView *)w runJavaScriptConfirmPanelWithMessage:(NSString *)m initiatedByFrame:(WKFrameInfo *)f completionHandler:(void (^)(BOOL))done {
  [question(@"Nara Clipper", m, @"OK", NSLocalizedString(@"Cancel", nil)) beginSheetModalForWindow:w.window completionHandler:^(NSModalResponse r) {
    done(r == NSAlertFirstButtonReturn);
  }];
}
@end
