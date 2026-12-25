// Package legal holds Tash's Terms & Conditions for the TUI, CLI and installer.
package legal

import "tash.dev/tash/internal/version"

// Version is the version of the Terms & Conditions text below.
const Version = version.TermsVer

// Text is the full Terms & Conditions, mirrored in TERMS.md at the repository
// root. Keep the two in sync (TestTermsMarkdownMatches is the guard).
const Text = `# Tash Terms & Conditions

Version 1.0 - Effective 20 December 2026

Tash is a terminal dashboard and companion command-line tool developed by Opencode and Nypr and owned and operated by Nypr Studioz ("Nypr Studioz", "we", "us", or "our"). These Terms & Conditions ("Terms") govern the installation and use of Tash, including its dashboard, command-line tools, embedded app catalog, Tashnet features, plugins and installers (together, the "Software").

## 1. Acceptance of Terms

By installing, running, copying, or using the Software, you agree to these Terms. If you do not agree to these Terms, do not install or use the Software. You must accept these Terms in the installer and before using the interactive dashboard for the first time. If the Terms are updated, you will be asked to accept the updated Terms.

## 2. License

The Software is licensed under the PolyForm Noncommercial License 1.0.0 (see the LICENSE.md file). The license permits noncommercial use only and includes strict conditions and termination terms. These Terms supplement, and do not replace, the PolyForm Noncommercial License 1.0.0. If there is a conflict between these Terms and the PolyForm Noncommercial License 1.0.0, the PolyForm Noncommercial License 1.0.0 governs your rights to the Software.

## 3. "As Is" - No Warranty

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY, FITNESS FOR A PARTICULAR PURPOSE, TITLE AND NON-INFRINGEMENT. We do not warrant that the Software will be uninterrupted, error-free, secure, free of harmful components, or that it will meet your requirements.

## 4. Limitation of Liability - Not Responsible for Any Damage

TO THE MAXIMUM EXTENT PERMITTED BY APPLICABLE LAW, NYPR STUDIOZ, OPENCODE, NYPR, AND THEIR RESPECTIVE AFFILIATES, CONTRIBUTORS, LICENSORS AND SUPPLIERS WILL NOT BE LIABLE OR RESPONSIBLE FOR ANY DAMAGE OF ANY KIND ARISING OUT OF OR RELATED TO THE INSTALLATION, USE, OR INABILITY TO USE THE SOFTWARE. THIS INCLUDES, WITHOUT LIMITATION, DIRECT, INDIRECT, INCIDENTAL, SPECIAL, CONSEQUENTIAL, EXEMPLARY OR PUNITIVE DAMAGES; LOSS OF OR DAMAGE TO DATA, FILES, SYSTEMS, HARDWARE, CONTAINERS, IMAGES, VOLUMES, CONFIGURATIONS OR NETWORKS; SERVICE INTERRUPTIONS; SECURITY INCIDENTS; LOST PROFITS OR REVENUE; OR ANY OTHER LOSS, EVEN IF ADVISED OF THE POSSIBILITY OF SUCH DAMAGE. YOU USE THE SOFTWARE ENTIRELY AT YOUR OWN RISK.

## 5. Your Responsibilities

You are solely responsible for:

- reviewing and backing up your systems, containers, volumes and data before installing or using the Software;
- every command you run, including anything launched from the built-in app catalog, plugins, shell scripts or package managers;
- safeguarding your Tashnet network key and any other credentials you configure; and
- complying with all applicable laws and the terms of any third-party services you use with the Software.

## 6. Third-Party Software and Services

The Software can inspect, install and manage third-party software such as Docker, Tailscale and catalog applications. Those components are governed by their own licenses and terms, and Nypr Studioz is not responsible for them. Installing required components through the Tash installer does not transfer responsibility for those components to Nypr Studioz.

## 7. Indemnity

To the extent permitted by law, you agree to indemnify and hold harmless Nypr Studioz, Opencode, Nypr, and their affiliates, contributors and licensors from any claims, damages, losses or expenses arising from your use of the Software or your breach of these Terms.

## 8. Changes and Termination

We may update these Terms for future versions of the Software. You may stop using the Software at any time. The disclaimers and limitations of liability in Sections 3 through 7 survive any termination of your use of the Software.

## 9. Contact and Credits

Tash is owned and operated by Nypr Studioz. Creators: Opencode and Nypr.
`
