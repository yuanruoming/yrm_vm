package virt

import (
	"errors"
	"regexp"
	"strings"
)

// KeepNetwork stands for connections this panel does not change: several, or unusual ones.
const KeepNetwork = "*"

var (
	interfaceBlock  = regexp.MustCompile(`(?s)<interface\b[^>]*>.*?</interface>`)
	interfaceStart  = regexp.MustCompile(`^<interface\b[^>]*>`)
	interfaceType   = regexp.MustCompile(`^<interface\b[^>]*\btype=['"]([a-z]+)['"]`)
	interfaceSource = regexp.MustCompile(`<source\b[^>]*\b(?:network|bridge)=(?:'([^']*)'|"([^"]*)")`)
)

// networkOf returns what a virtual machine is connected to, as in Spec.
func networkOf(desc string) string {
	blocks := interfaceBlock.FindAllString(desc, -1)
	if len(blocks) == 0 {
		return ""
	}
	kind, source := interfaceType.FindStringSubmatch(blocks[0]), interfaceSource.FindStringSubmatch(blocks[0])
	if len(blocks) > 1 || kind == nil || source == nil || (kind[1] != "network" && kind[1] != "bridge") || strings.Contains(blocks[0], "<virtualport") {
		return KeepNetwork
	}
	return kind[1] + ":" + unescape(source[1]+source[2])
}

// networkSource returns the type of an interface and its source.
func networkSource(network string) (kind, source string) {
	kind, name, _ := strings.Cut(network, ":")
	return kind, "<source " + kind + "='" + escape(name) + "'/>"
}

func interfaceXML(network string) string {
	if network == "" {
		return ""
	}
	kind, source := networkSource(network)
	return "<interface type='" + kind + "'>" + source + "<model type='virtio'/></interface>"
}

// setNetwork connects a virtual machine to something else. Its network card stays the same
// one, so that the system inside keeps its settings.
func setNetwork(desc, network string) (string, error) {
	if interfaceBlock.MatchString(desc) {
		return interfaceBlock.ReplaceAllStringFunc(desc, func(block string) string {
			if network == "" {
				return ""
			}
			kind, source := networkSource(network)
			start := interfaceStart.FindString(block)
			return "<interface type='" + kind + "'>" + source + sourceElement.ReplaceAllString(block[len(start):], "")
		}), nil
	}
	at := strings.LastIndex(desc, "</devices>")
	if at < 0 {
		return "", errors.New("the definition has no devices")
	}
	return desc[:at] + interfaceXML(network) + desc[at:], nil
}
