package directive

import "strings"

// DetectProtocol determines the wire protocol and implicit streaming behavior from URL path.
func DetectProtocol(path string, query string) (proto Protocol, pathForcesStream bool, bedrockBinary bool, pathModel string) {
	p := strings.ToLower(path)
	switch {
	case strings.Contains(p, ":streamgeneratecontent"):
		return ProtoGemini, true, false, extractModelFromGeminiPath(path)
	case strings.Contains(p, ":generatecontent"):
		return ProtoGemini, false, false, extractModelFromGeminiPath(path)
	case strings.Contains(p, "/invoke-with-response-stream"):
		return ProtoAnthropic, true, true, extractModelFromBedrockPath(path)
	case strings.Contains(p, "/model/") && strings.HasSuffix(p, "/invoke"):
		return ProtoAnthropic, false, false, extractModelFromBedrockPath(path)
	case strings.Contains(p, ":streamrawpredict"):
		return ProtoAnthropic, true, false, extractModelFromVertexPath(path)
	case strings.Contains(p, ":rawpredict"):
		return ProtoAnthropic, false, false, extractModelFromVertexPath(path)
	case strings.HasSuffix(p, "/messages") || strings.Contains(p, "/messages/"):
		return ProtoAnthropic, false, false, ""
	case strings.HasSuffix(p, "/responses"):
		return ProtoOpenAIResponses, false, false, ""
	default:
		_ = query
		return ProtoOpenAIChat, false, false, extractDeploymentFromAzurePath(path)
	}
}

func extractModelFromGeminiPath(path string) string {
	idx := strings.LastIndex(path, "/models/")
	if idx == -1 {
		return "gemini-2.5-pro"
	}
	rest := path[idx+len("/models/"):]
	if colon := strings.IndexByte(rest, ':'); colon != -1 {
		return rest[:colon]
	}
	return rest
}

func extractModelFromBedrockPath(path string) string {
	idx := strings.Index(path, "/model/")
	if idx == -1 {
		return "anthropic.claude-sonnet-4-5-v1:0"
	}
	rest := path[idx+len("/model/"):]
	if slash := strings.IndexByte(rest, '/'); slash != -1 {
		return rest[:slash]
	}
	return rest
}

func extractModelFromVertexPath(path string) string {
	idx := strings.LastIndex(path, "/models/")
	if idx == -1 {
		return "claude-sonnet-4-5"
	}
	rest := path[idx+len("/models/"):]
	if colon := strings.IndexByte(rest, ':'); colon != -1 {
		return rest[:colon]
	}
	return rest
}

func extractDeploymentFromAzurePath(path string) string {
	idx := strings.Index(path, "/deployments/")
	if idx == -1 {
		return ""
	}
	rest := path[idx+len("/deployments/"):]
	if slash := strings.IndexByte(rest, '/'); slash != -1 {
		return rest[:slash]
	}
	return rest
}
