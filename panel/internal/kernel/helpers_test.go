package kernel

// Render produces the kernel configuration for the given enabled inbounds.
// Inbounds must already be normalized.
func Render(kernelType string, inbounds []Inbound) (Rendered, error) {
	return RenderWith(kernelType, inbounds, RenderOptions{})
}

// CheckChain reports whether a kernel can dial the given endpoint as a
// chained outbound.
func CheckChain(kernelType string, via Endpoint) error {
	return CheckChainWith(kernelType, via, RenderOptions{})
}

// SingboxOutbounds renders the sing-box client outbounds (1.11+ schema) for
// an endpoint. The first one carries the endpoint's tag; ShadowTLS adds a
// second outbound the first detours through. Snell is left out: only
// sing-box 1.14+ has it (see singboxOutbounds).
func SingboxOutbounds(e Endpoint) ([]map[string]interface{}, bool) {
	return singboxOutbounds(e, false)
}

// UserFromMark is the inverse of UserMark (0 for other marks).
func UserFromMark(mark int64) int64 {
	if mark&^userMarkMax != userMarkBase {
		return 0
	}
	return mark & userMarkMax
}
