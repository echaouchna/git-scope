package dirwalk

import "syscall"

func readStamp(path string) (stamp, bool) {
	var st syscall.Stat_t
	if err := syscall.Lstat(path, &st); err != nil || st.Mode&syscall.S_IFMT != syscall.S_IFDIR {
		return stamp{}, false
	}
	return stamp{inode: st.Ino, ctime: syscall.TimespecToNsec(st.Ctimespec)}, true
}
