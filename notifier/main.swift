// Macelium.app posts macelium's notifications, which macOS shows with the
// name and icon of the app that posts them.
//
//   status                  print allowed, denied or undetermined
//   request                 ask for permission, and exit once it is answered
//   post <title> <message>  post, replacing the last notification
//   clear                   remove the notifications it posted
//
// With no command it does nothing: macOS launches it that way when a
// notification is clicked.

import CoreServices
import Foundation
import UserNotifications

func fail(_ why: String) -> Never {
    FileHandle.standardError.write(Data((why + "\n").utf8))
    exit(1)
}

// Ends the process if macOS has not answered in time.
func giveUpAfter(seconds: Int) {
    DispatchQueue.global().asyncAfter(deadline: .now() + .seconds(seconds)) {
        fail("no answer from macOS in \(seconds)s")
    }
}

let args = Array(CommandLine.arguments.dropFirst())
if !args.isEmpty {
    // request waits for a person.
    if args[0] != "request" { giveUpAfter(seconds: 5) }
    // Each Homebrew upgrade moves the app, and macOS reads its permission as
    // undetermined at a path Launch Services does not know.
    let registered = LSRegisterURL(Bundle.main.bundleURL as CFURL, false)
    if registered != noErr { fail("LSRegisterURL returned \(registered)") }
}
switch (args.first, args.count) {
case (nil, _):
    exit(0)

case ("status", 1):
    UNUserNotificationCenter.current().getNotificationSettings { settings in
        switch settings.authorizationStatus {
        case .notDetermined: print("undetermined")
        case .denied: print("denied")
        default: print("allowed")
        }
        exit(0)
    }

case ("request", 1):
    UNUserNotificationCenter.current().requestAuthorization(options: [.alert]) { _, error in
        if let error { fail(error.localizedDescription) }
        exit(0)
    }

case ("post", 3):
    let content = UNMutableNotificationContent()
    content.title = args[1]
    content.body = args[2]
    // Each notification replaces the last by removing it. Sharing an
    // identifier would too, but the first after an upgrade moved the app would
    // then show no banner (observed on macOS 27.2).
    let request = UNNotificationRequest(identifier: UUID().uuidString, content: content, trigger: nil)
    let center = UNUserNotificationCenter.current()
    center.removeAllDeliveredNotifications()
    center.add(request) { error in
        if let error { fail(error.localizedDescription) }
        exit(0)
    }

case ("clear", 1):
    let center = UNUserNotificationCenter.current()
    center.getNotificationSettings { settings in
        // Without permission the app has posted nothing to remove.
        guard settings.authorizationStatus == .authorized else { exit(0) }
        center.removeAllDeliveredNotifications()
        // The removal has no completion handler, so this checks it took.
        center.getDeliveredNotifications { left in
            if !left.isEmpty { fail("\(left.count) notifications left after removing them") }
            exit(0)
        }
    }

default:
    FileHandle.standardError.write(Data("usage: Macelium [status | request | post <title> <message> | clear]\n".utf8))
    exit(2)
}
dispatchMain()
