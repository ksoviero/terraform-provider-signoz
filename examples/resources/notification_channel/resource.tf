# Notification channel examples (`AlertmanagertypesChannelConfig` in SigNoz OpenAPI).
# `config` has a `kind` and that kind's settings in `spec`, in camelCase. Other kinds: msteams,
# googlechat, jira, jsmops, incidentio, telegram.
# Required/optional comments follow the provider schema and SigNoz's API.

resource "signoz_notification_channel" "slack" {
  name = "terraform-slack" # required (Terraform); changing it replaces the channel

  config = jsonencode({
    kind = "slack"
    spec = {
      apiUrl       = "https://hooks.slack.com/services/XXX/YYY/ZZZ" # required
      channel      = "#alerts"                                      # optional
      sendResolved = true                                           # optional
      # optional
      title = "{{ range .Alerts }}{{ .Annotations.summary }}\n{{ end }}"
      # optional
      text = "{{ range .Alerts.Firing }}:fire: {{ .Annotations.description }}\n{{ end }}{{ range .Alerts.Resolved }}:white_check_mark: {{ .Annotations.description }}\n{{ end }}"
      # optional
      color  = "{{ if eq .Status \"firing\" }}danger{{ else }}good{{ end }}"
      footer = "SigNoz | signoz.example.com" # optional
    }
  })
}

resource "signoz_notification_channel" "email" {
  name = "terraform-email"

  config = jsonencode({
    kind = "email"
    spec = {
      to           = "oncall@example.com" # required; comma separated
      sendResolved = true                 # optional, default false
      # optional: SigNoz has a default template
      html = <<-EOT
        <h2>{{ .Status | toUpper }}: {{ .CommonLabels.alertname }}</h2>
        {{ range .Alerts.Firing }}
        <p><strong>{{ .Annotations.summary }}</strong><br/>{{ .Annotations.description }}</p>
        {{ end }}
      EOT
    }
  })
}

resource "signoz_notification_channel" "webhook" {
  name = "terraform-webhook"

  config = jsonencode({
    kind = "webhook"
    spec = {
      url          = "https://hooks.example.com/signoz/alerts" # required
      sendResolved = true                                      # optional, default true
      bearerToken  = "your-webhook-bearer-token"               # optional; not with username or password
    }
  })
}

resource "signoz_notification_channel" "webhook_basic_auth" {
  name = "terraform-webhook-basic-auth"

  config = jsonencode({
    kind = "webhook"
    spec = {
      url      = "https://hooks.example.com/signoz/alerts" # required
      username = "signoz"                                  # optional
      password = "your-webhook-password"                   # optional
    }
  })
}

resource "signoz_notification_channel" "pagerduty" {
  name = "terraform-pagerduty"

  config = jsonencode({
    kind = "pagerduty"
    spec = {
      routingKey   = "your-pagerduty-events-api-v2-routing-key" # required (Events API v2)
      sendResolved = true                                       # optional, default true
      client       = "SigNoz"                                   # optional
      clientUrl    = "https://signoz.example.com/alerts"        # optional
      description  = "{{ .CommonLabels.alertname }}"            # optional
      severity     = "critical"                                 # optional: critical, error, warning or info
      details = {                                               # optional
        num_firing = "{{ .Alerts.Firing | len }}"
      }
    }
  })
}

resource "signoz_notification_channel" "opsgenie" {
  name = "terraform-opsgenie"

  config = jsonencode({
    kind = "opsgenie"
    spec = {
      apiKey       = "your-opsgenie-api-key"                # required
      sendResolved = true                                   # optional
      message      = "{{ .CommonLabels.alertname }}"        # optional
      description  = "{{ .CommonAnnotations.description }}" # optional
      source       = "SigNoz"                               # optional
      priority     = "P2"                                   # optional
    }
  })
}
