package zabbix

// TemplateGroupsGet Wrapper for templategroup.get (Zabbix 6.2+, where template groups
// are separate from host groups). It returns the groups as HostGroups, because the
// objects have the same fields.
// https://www.zabbix.com/documentation/6.2/en/manual/api/reference/templategroup/get
func (api *API) TemplateGroupsGet(params Params) (res HostGroups, err error) {
	if _, present := params["output"]; !present {
		params["output"] = "extend"
	}
	err = api.CallWithErrorParse("templategroup.get", params, &res)
	return
}
