package logx

// Private does nothing on Windows: the log lives in the service's folder,
// which only SYSTEM and Administrators can read (sysx.SecureDir).
func Private(string) {}
