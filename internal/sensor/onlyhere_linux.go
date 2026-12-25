package sensor

import "golang.org/x/sys/unix"

// remoteFS: os sistemas de arquivos que não moram neste computador, ou que não dá para saber (o FUSE serve ao sshfs e ao Google Drive).
var remoteFS = map[int64]bool{unix.NFS_SUPER_MAGIC: true, unix.SMB_SUPER_MAGIC: true, unix.CIFS_SUPER_MAGIC: true, unix.SMB2_SUPER_MAGIC: true,
	unix.FUSE_SUPER_MAGIC: true, unix.AFS_SUPER_MAGIC: true, unix.CEPH_SUPER_MAGIC: true, unix.V9FS_MAGIC: true, unix.AUTOFS_SUPER_MAGIC: true, unix.PROC_SUPER_MAGIC: true, unix.SYSFS_MAGIC: true, unix.TMPFS_MAGIC: true}

func localDisk(path string) bool {
	var st unix.Statfs_t
	return unix.Statfs(path, &st) == nil && !remoteFS[int64(st.Type)] //nolint:unconvert // o tipo muda com o processador
}
