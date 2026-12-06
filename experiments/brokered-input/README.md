# Krasis Input Path Test

This program is an independent experiment that sends Esc once only on B, without any Krasis connection.
Must run as package MSIX with `inputInjectionBrokered` privileges. If you run it as a regular EXE or the
package installation fails, the input API will not be available.

The default build only creates unsigned packages. Separate test signing briefly creates a non-exportable
private key valid for one week in the user certificate store on this PC and removes it after signing the
package. Leave only the public certificate in the output folder. It does not automatically trust the test
certificate to B or install the package. This repository does not contain development certificates or
private keys.

The PIN exam is separate from the existing g60 administrator `SendInput` exam. Instead of entering a PIN,
just send Esc or a left click where the pointer is placed. The Administrator PowerShell exam also doesn't
run any commands. For both, you should see the actual effect on the B screen. For click tests, place the
pointer somewhere safe and not on the button.

Only if B allows installation, put the public `.cer` file into the **Trusted People on Local Computer**
repository and open the signed `.msix` file. The fingerprint of the certificate is checked against
`TEST-CERT-DETAILS.txt`. When you start the app and test admin PowerShell, use B's physical keyboard to
write test characters on a blank command line and see if Esc clears them. The PIN test simply sees the
window close without entering a PIN. After both exams, uninstall the app and remove the exam certificate
with the same fingerprint from the trusted user store.
