package zabbix

import (
	"strconv"

	"github.com/AlekSi/reflector"
)

// https://www.zabbix.com/documentation/2.0/manual/appendix/api/proxy/definitions
type Proxy struct {
	ProxyId    string        `json:"proxyid,omitempty"`
	Host       string        `json:"host,omitempty"`   // "name" in Zabbix >= 7.0
	Status     StatusType    `json:"status,omitempty"` // "operating_mode" in Zabbix >= 7.0
	LastAccess TimestampType `json:"lastaccess,omitempty"`

	// Fields below used only when creating proxies
	Interfaces ProxyInterfaces `json:"interfaces,omitempty"`

	// https://www.zabbix.com/documentation/2.2/manual/appendix/api/proxy/definitions
	Interface *ProxyInterface `json:"interface,omitempty"`

	// https://www.zabbix.com/documentation/6.0/en/manual/api/reference/proxy/object
	Address string `json:"proxy_address,omitempty"`

	// https://www.zabbix.com/documentation/3.0/manual/appendix/api/proxy/definitions
	Description    string `json:"description"`
	TlsConnect     int    `json:"tls_connect,omitempty"`
	TlsAccept      int    `json:"tls_accept,omitempty"`
	TlsPskIdentity string `json:"tls_psk_identity,omitempty"`
	TlsPsk         string `json:"tls_psk,omitempty"`
}

type Proxies []Proxy

// Wrapper for proxy.get: https://www.zabbix.com/documentation/2.0/manual/appendix/api/proxy/get
func (api *API) ProxiesGet(params Params) (res Proxies, err error) {
	if _, present := params["output"]; !present {
		params["output"] = "extend"
	}

	v7, err := api.VersionAtLeast(7, 0)
	if err != nil {
		return
	}
	if v7 {
		var raw []proxy70
		if err = api.CallWithErrorParse("proxy.get", params, &raw); err != nil {
			return
		}
		for _, p := range raw {
			res = append(res, p.toProxy())
		}
		return
	}

	response, err := api.CallWithError("proxy.get", params)
	if err != nil {
		return
	}

	reflector.MapsToStructs2(response.Result.([]interface{}), &res, reflector.Strconv, "json")
	return
}

// Gets proxy by Id only if there is exactly 1 matching proxy.
func (api *API) ProxyGetById(id string) (res *Proxy, err error) {
	proxies, err := api.ProxiesGet(Params{"proxyids": id})
	if err != nil {
		return
	}

	if len(proxies) == 1 {
		res = &proxies[0]
	} else {
		e := ExpectedOneResult(len(proxies))
		err = &e
	}
	return
}

// Gets proxy by Proxy only if there is exactly 1 matching proxy.
func (api *API) ProxyGetByProxy(proxy string) (res *Proxy, err error) {
	field := "host"
	if v7, verr := api.VersionAtLeast(7, 0); verr == nil && v7 {
		field = "name"
	}
	proxies, err := api.ProxiesGet(Params{"filter": map[string]string{field: proxy}})
	if err != nil {
		return
	}

	if len(proxies) == 1 {
		res = &proxies[0]
	} else {
		e := ExpectedOneResult(len(proxies))
		err = &e
	}
	return
}

// Wrapper for proxy.create: https://www.zabbix.com/documentation/2.2/manual/appendix/api/proxy/create
func (api *API) ProxiesCreate(proxies Proxies) (err error) {
	payload, err := api.proxiesPayload(proxies)
	if err != nil {
		return
	}
	response, err := api.CallWithError("proxy.create", payload)
	if err != nil {
		return
	}

	result := response.Result.(map[string]interface{})
	proxyids := result["proxyids"].([]interface{})
	for i, id := range proxyids {
		proxies[i].ProxyId = id.(string)
	}
	return
}

func (api *API) ProxiesUpdate(proxies Proxies) (err error) {
	payload, err := api.proxiesPayload(proxies)
	if err != nil {
		return
	}
	_, err = api.CallWithError("proxy.update", payload)
	return
}

// proxiesPayload returns proxies in the shape expected by the server version.
func (api *API) proxiesPayload(proxies Proxies) (interface{}, error) {
	v7, err := api.VersionAtLeast(7, 0)
	if err != nil {
		return nil, err
	}
	if !v7 {
		return proxies, nil
	}
	res := make([]proxy70, len(proxies))
	for i, p := range proxies {
		res[i] = newProxy70(p)
	}
	return res, nil
}

// proxy70 is the proxy object of Zabbix >= 7.0.
// https://www.zabbix.com/documentation/7.0/en/manual/api/reference/proxy/object
// All fields are strings so zero values like operating_mode "0" are still sent.
type proxy70 struct {
	ProxyID          string `json:"proxyid,omitempty"`
	Name             string `json:"name,omitempty"`
	OperatingMode    string `json:"operating_mode,omitempty"` // 0 active, 1 passive
	Description      string `json:"description"`
	AllowedAddresses string `json:"allowed_addresses,omitempty"` // active proxies
	Address          string `json:"address,omitempty"`           // passive proxies
	Port             string `json:"port,omitempty"`              // passive proxies
	TlsConnect       string `json:"tls_connect,omitempty"`
	TlsAccept        string `json:"tls_accept,omitempty"`
	TlsPskIdentity   string `json:"tls_psk_identity,omitempty"`
	TlsPsk           string `json:"tls_psk,omitempty"`
	LastAccess       string `json:"lastaccess,omitempty"`
}

func itoaNonZero(i int) string {
	if i == 0 {
		return ""
	}
	return strconv.Itoa(i)
}

func newProxy70(p Proxy) proxy70 {
	res := proxy70{
		ProxyID:        p.ProxyId,
		Name:           p.Host,
		OperatingMode:  "0",
		Description:    p.Description,
		TlsConnect:     itoaNonZero(p.TlsConnect),
		TlsAccept:      itoaNonZero(p.TlsAccept),
		TlsPskIdentity: p.TlsPskIdentity,
		TlsPsk:         p.TlsPsk,
	}
	if p.Status == PassiveProxy {
		res.OperatingMode = "1"
		if i := p.Interface; i != nil {
			res.Address = i.IP
			if i.UseIP == 0 && i.DNS != "" || i.IP == "" {
				res.Address = i.DNS
			}
			res.Port = i.Port
		}
	} else {
		res.AllowedAddresses = p.Address
	}
	return res
}

func (p proxy70) toProxy() Proxy {
	res := Proxy{
		ProxyId:        p.ProxyID,
		Host:           p.Name,
		Status:         ActiveProxy,
		Description:    p.Description,
		TlsPskIdentity: p.TlsPskIdentity,
		TlsPsk:         p.TlsPsk,
	}
	res.TlsConnect, _ = strconv.Atoi(p.TlsConnect)
	res.TlsAccept, _ = strconv.Atoi(p.TlsAccept)
	if n, err := strconv.ParseUint(p.LastAccess, 10, 64); err == nil {
		res.LastAccess = TimestampType(n)
	}
	if p.OperatingMode == "1" {
		res.Status = PassiveProxy
		res.Interface = &ProxyInterface{IP: p.Address, Port: p.Port, UseIP: 1}
	} else {
		res.Address = p.AllowedAddresses
	}
	return res
}

// Wrapper for proxy.delete: https://www.zabbix.com/documentation/2.2/manual/appendix/api/proxy/delete
// Cleans ProxyId in all proxies elements if call succeed.
func (api *API) ProxiesDelete(proxies Proxies) (err error) {
	ids := make([]string, len(proxies))
	for i, proxy := range proxies {
		ids[i] = proxy.ProxyId
	}

	err = api.ProxiesDeleteByIds(ids)
	if err == nil {
		for i := range proxies {
			proxies[i].ProxyId = ""
		}
	}
	return
}

// Wrapper for proxy.delete: https://www.zabbix.com/documentation/2.2/manual/appendix/api/proxy/delete
func (api *API) ProxiesDeleteByIds(ids []string) (err error) {
	proxyIds := make([]map[string]string, len(ids))
	for i, id := range ids {
		proxyIds[i] = map[string]string{"proxyid": id}
	}

	response, err := api.CallWithError("proxy.delete", proxyIds)
	if err != nil {
		// Zabbix 2.4 uses new syntax only
		if e, ok := err.(*Error); ok && e.Code == ZbxApiErrorParameters {
			response, err = api.CallWithError("proxy.delete", ids)
		}
	}
	if err != nil {
		return
	}

	result := response.Result.(map[string]interface{})
	proxyids := result["proxyids"].([]interface{})
	if len(ids) != len(proxyids) {
		err = &ExpectedMore{len(ids), len(proxyids)}
	}
	return
}
