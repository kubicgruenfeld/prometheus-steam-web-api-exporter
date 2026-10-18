# prometheus-steam-web-api-exporter

Prometheus exporter for the Steam Web API (playtime, profiles and store prices)

## Install

```sh
kubectl create secret generic steam-api-key --from-literal=api-key=<your key>
helm install steam-exporter oci://ghcr.io/kubicgruenfeld/charts/prometheus-steam-web-api-exporter \
  --set steam.existingSecret=steam-api-key \
  --set 'steam.ids={76561198000000001}'
```

The exporter polls Steam itself, so the chart always runs a single replica.
With the Prometheus Operator, set `serviceMonitor.enabled` and
`prometheusRule.enabled`.

## Values

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| affinity | object | `{}` | Affinity. |
| extraArgs | list | `[]` | Extra command line flags, see `--help`. |
| fullnameOverride | string | `""` | Override the full resource name. |
| grafanaDashboard.annotations | object | `{}` | Annotations of the ConfigMap, e.g. grafana_folder to choose the folder when the sidecar's folderAnnotation is set. |
| grafanaDashboard.enabled | bool | `false` | Create a ConfigMap with the Grafana dashboard, for the Grafana sidecar (kube-prometheus-stack, grafana chart) to load. |
| grafanaDashboard.labels | object | `{"grafana_dashboard":"1"}` | Labels of the ConfigMap; the sidecar picks up ConfigMaps with grafana_dashboard by default. |
| image.pullPolicy | string | `"IfNotPresent"` | Image pull policy. |
| image.repository | string | `"ghcr.io/kubicgruenfeld/prometheus-steam-web-api-exporter"` | Image repository. |
| image.tag | string | `""` | Image tag. Defaults to the chart's appVersion. |
| imagePullSecrets | list | `[]` | Pull secrets for the image. |
| log.format | string | `"logfmt"` | Log format: logfmt or json. |
| log.level | string | `"info"` | Log level: debug, info, warn or error. |
| nameOverride | string | `""` | Override the chart name in resource names. |
| nodeSelector | object | `{}` | Node selector. |
| persesDashboard.enabled | bool | `false` | Create a PersesDashboard for the Perses operator (perses.dev/v1alpha2). The dashboard lands in the Perses project named after the release namespace. |
| persesDashboard.instanceSelector | object | `{}` | Perses instances to create the dashboard in (default: all). |
| persesDashboard.labels | object | `{}` | Extra labels of the PersesDashboard. |
| podAnnotations | object | `{}` | Annotations for the pod. |
| podLabels | object | `{}` | Labels for the pod. |
| podSecurityContext | object | `{"runAsGroup":65532,"runAsNonRoot":true,"runAsUser":65532,"seccompProfile":{"type":"RuntimeDefault"}}` | Pod security context. |
| priorityClassName | string | `""` | Priority class name. |
| prometheusRule.additionalRules | list | `[]` | Additional rules appended to the default alerts. |
| prometheusRule.alertLabels | object | `{"severity":"warning"}` | Labels added to every default alert. |
| prometheusRule.enabled | bool | `false` | Create a PrometheusRule with alerts for the exporter. |
| prometheusRule.labels | object | `{}` | Extra labels, e.g. to match the operator's ruleSelector. |
| resources | object | `{"limits":{"memory":"128Mi"},"requests":{"cpu":"10m","memory":"32Mi"}}` | Container resources. |
| securityContext | object | `{"allowPrivilegeEscalation":false,"capabilities":{"drop":["ALL"]},"readOnlyRootFilesystem":true}` | Container security context. |
| service.annotations | object | `{}` | Service annotations. |
| service.port | int | `6630` | Service port. |
| service.type | string | `"ClusterIP"` | Service type. |
| serviceMonitor.enabled | bool | `false` | Create a ServiceMonitor for the Prometheus Operator. |
| serviceMonitor.interval | string | `"1m"` | Scrape interval. The exporter only changes data every steam.playerRefreshInterval, so scraping more often adds nothing. |
| serviceMonitor.labels | object | `{}` | Extra labels, e.g. to match the operator's serviceMonitorSelector. |
| serviceMonitor.metricRelabelings | list | `[]` | Relabelings applied to scraped samples. |
| serviceMonitor.relabelings | list | `[]` | Relabelings applied before scraping. |
| serviceMonitor.scrapeTimeout | string | `"10s"` | Scrape timeout. |
| steam.achievements | bool | `false` | Export unlocked achievements per played game (one API request per game whenever its playtime changes). |
| steam.apiKey | string | `""` | Steam Web API key. The chart stores it in a Secret. Prefer existingSecret. |
| steam.existingSecret | string | `""` | Name of an existing Secret holding the API key. Takes precedence over apiKey. |
| steam.existingSecretKey | string | `"api-key"` | Key of the API key in existingSecret. |
| steam.familySharedGames | bool | `true` | Also export games borrowed through Steam Families. |
| steam.ids | list | `[]` | Players to export (required): SteamID64s, custom profile URL names (steamcommunity.com/id/<name>) or profile URLs. |
| steam.playerRefreshInterval | string | `"5m"` | How often player profiles and libraries are fetched. |
| steam.priceRefreshInterval | string | `"24h"` | How often each game's store price is fetched again. |
| steam.prices | bool | `true` | Export store prices of owned games. |
| steam.storeCountry | string | `"us"` | Two-letter country code of the store whose prices are exported. |
| tolerations | list | `[]` | Tolerations. |
