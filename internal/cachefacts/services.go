package cachefacts

import (
	corev1 "k8s.io/api/core/v1"
	discoveryv1 "k8s.io/api/discovery/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
)

// ServiceFact is what the cache keeps of a Service.
type ServiceFact struct {
	Namespace, Name, Type string
	Ports                 []ServicePort
}

// ServicePort is one Service port. Target is the numeric target port, the
// port itself when unset, and 0 when the target port is a name; TargetName
// is that name. Protocol is "TCP" when unset.
type ServicePort struct {
	Name         string
	Port, Target int32
	Protocol     string
	TargetName   string
}

// SlicePort is one EndpointSlice port; an unnamed port has the name "".
type SlicePort struct {
	Name string
	Port int32
}

// SliceFact is what the cache keeps of an EndpointSlice. A Service may have
// several, so slices are never merged. Ready[i] counts the slice's ready
// endpoints for Ports[i]; an endpoint with ready unset counts as ready.
// Total counts every endpoint, ready or not. AddressType is the slice's
// family, such as "IPv4"; a dual-stack Service has a slice per family.
type SliceFact struct {
	Namespace, Service string
	Ports              []SlicePort
	Ready              []int
	Total              int
	AddressType        string
}

// known returns the constant for a common enum value, so entries share its bytes.
func known(s string, consts ...string) string {
	for _, c := range consts {
		if s == c {
			return c
		}
	}
	return s
}

// ServiceFactOf projects a Service; labels, selector and IPs are dropped.
func ServiceFactOf(svc *corev1.Service) ServiceFact {
	f := ServiceFact{Namespace: svc.Namespace, Name: svc.Name,
		Type: known(string(svc.Spec.Type), "ClusterIP", "NodePort", "LoadBalancer", "ExternalName"), Ports: make([]ServicePort, 0, len(svc.Spec.Ports))}
	for _, p := range svc.Spec.Ports {
		var target int32
		var targetName string
		switch tp := p.TargetPort; {
		case tp.Type == intstr.String:
			targetName = tp.StrVal
		case tp.IntVal == 0:
			target = p.Port
		default:
			target = tp.IntVal
		}
		proto := known(string(p.Protocol), "TCP", "UDP", "SCTP")
		if proto == "" {
			proto = string(corev1.ProtocolTCP)
		}
		f.Ports = append(f.Ports, ServicePort{Name: p.Name, Port: p.Port, Target: target, Protocol: proto, TargetName: targetName})
	}
	return f
}

// SliceFactOf projects an EndpointSlice; addresses, nodes and targets are dropped.
func SliceFactOf(es *discoveryv1.EndpointSlice) SliceFact {
	ready := 0
	for _, e := range es.Endpoints {
		if e.Conditions.Ready == nil || *e.Conditions.Ready {
			ready++
		}
	}
	f := SliceFact{Namespace: es.Namespace, Service: es.Labels[discoveryv1.LabelServiceName], Ports: make([]SlicePort, len(es.Ports)),
		Ready: make([]int, len(es.Ports)), Total: len(es.Endpoints), AddressType: known(string(es.AddressType), "IPv4", "IPv6", "FQDN")}
	for i, p := range es.Ports {
		if p.Name != nil {
			f.Ports[i].Name = *p.Name
		}
		if p.Port != nil {
			f.Ports[i].Port = *p.Port
		}
		// Every endpoint of a slice serves all its ports.
		f.Ready[i] = ready
	}
	return f
}
