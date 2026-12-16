package domain

func MCPRead(name string) bool {
	switch name {
	case "project", "cases", "runs", "results", "defects", "reports":
		return true
	}
	return false
}
func MCPLifetime(days int32) bool { return days >= 1 && days <= 90 }
