package handler

func buildDashboardInsightsQuery(rangeParam, appID string) (string, []interface{}) {
	where, _, _, _ := rangeToWhereClause(rangeParam)
	args := make([]interface{}, 0, 1)
	if appID != "" {
		where += " AND app_id = ?"
		args = append(args, appID)
	}

	query := `SELECT dimension, value, total, blocked, challenged
FROM (
	SELECT
		multiIf(grouping(ip) = 0, 'ip', grouping(host) = 0, 'host', grouping(country) = 0, 'country', grouping(asn_org) = 0, 'provider', grouping(device_type) = 0, 'device', 'os') AS dimension,
		multiIf(grouping(ip) = 0, ip, grouping(host) = 0, host, grouping(country) = 0, country, grouping(asn_org) = 0, asn_org, grouping(device_type) = 0, device_type, os) AS value,
		if(dimension IN ('ip', 'host'), countIf(action IN ('block', 'challenge') AND action NOT IN ('challenge_solved', 'challenge_failed')), count()) AS total,
		countIf(action = 'block') AS blocked,
		countIf(action = 'challenge') AS challenged
	FROM waf_events
	WHERE ` + where + `
	GROUP BY GROUPING SETS ((ip), (host), (country), (asn_org), (device_type), (os))
)
WHERE value != '' AND total > 0
ORDER BY dimension ASC, total DESC
LIMIT 20 BY dimension`

	return query, args
}
