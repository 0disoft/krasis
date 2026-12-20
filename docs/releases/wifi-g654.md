## Krasis Wi-Fi Preview g654

### Accurate Ubuntu automatic channel versions

The Updates window could show an older Ubuntu channel version even after a successful automatic update. This happened when the system APT index and the index used by the Krasis updater differed.

- Ubuntu now reports the version from the dedicated Krasis APT index. Both the local app and its paired Windows app use that same observation.
- If the dedicated index is missing or unreadable, the automatic channel version appears as unknown. A manual PackageKit check no longer overrides it.
- Opening Updates reads the cached index without starting a network refresh. Update schedules, installation settings and pairings are unchanged.

### Updating

Leave both apps running and both computers idle to receive g654 through the Windows Wi-Fi Preview feed and Ubuntu APT. Windows may request administrator approval for protected input.

For manual installation, verify the Windows x64 ZIP or Ubuntu amd64 DEB against `SHA256SUMS.txt`.
