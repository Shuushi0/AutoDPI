# Security

AutoDPI runs as root (macOS) or SYSTEM (Windows) and handles the computer's network traffic. A weakness in
it matters, and reports are welcome.

## Reporting a vulnerability

Please do not open a public issue for it. Use GitHub's private report instead: on the repository page,
**Security → Report a vulnerability**. Say what the weakness is, how to reproduce it, and which version
and system you saw it on (the version line in the app).

You will get an answer there. A fix goes out as a new release; installed copies announce it and install
it when the user presses Update.

## What counts

- Anything that lets another account on the same computer, or a web page open in the browser, control the
  service, read what it stores (the learned lists, the log) or run code with its rights. By design, people
  signed in to a Windows computer, and administrators on macOS, can use the service through the AutoDPI
  window: see the lists and recent events, pause it or shut it down.
- Anything that lets someone on the network make AutoDPI install something, send traffic somewhere it
  should not go, or leave the computer's DNS or routes in a broken state.
- A flaw in how updates are signed or checked.

Not a vulnerability, though worth an ordinary issue: a site that does not open, a network AutoDPI cannot
get through, a crash.

## Supported versions

The newest release. Older ones get no fixes; update to the newest.

---

**Türkçe.** Bir güvenlik açığı bulduysanız herkese açık bir sorun (issue) açmayın. Depo sayfasında
**Security → Report a vulnerability** ile özel olarak bildirin: açığın ne olduğunu, nasıl yeniden
üretildiğini, hangi sürümde ve sistemde gördüğünüzü yazın. Düzeltme yeni bir sürüm olarak çıkar; yalnızca
en yeni sürüm desteklenir.
