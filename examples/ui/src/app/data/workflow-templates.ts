import {
  STEP_TYPE,
  TRIGGER_TYPE,
  WorkflowDefinition,
} from '../models/workflow.models';

export interface WorkflowTemplate {
  id: string;
  name: string;
  category: string;
  summary: string;
  integrations: string[];
  sampleRunInput: string;
  definition: WorkflowDefinition;
}

export const WORKFLOW_TEMPLATES: readonly WorkflowTemplate[] = [
  {
    id: 'tpl-stripe-hubspot-slack',
    name: 'Stripe Payment → HubSpot CRM & Slack Deal Alert',
    category: 'Payments & CRM',
    summary:
      'Verifies a Stripe PaymentIntent, forks in parallel to upsert a HubSpot CRM contact and post a celebratory Slack deal alert, then joins results.',
    integrations: ['Stripe', 'HubSpot', 'Slack'],
    sampleRunInput:
      '{"paymentIntentId":"pi_3Qx8Ab2eZvKYlo2C","customerEmail":"alice@acme.io","firstName":"Alice","lastName":"Carter","amount":299.00}',
    definition: {
      id: 'stripe-hubspot-slack',
      name: 'Stripe Payment to HubSpot & Slack',
      version: '1.0',
      description:
        'Verifies Stripe payment details, syncs the buyer to HubSpot CRM, and notifies the revenue channel on Slack.',
      startStepId: 'start',
      config: [
        { key: 'stripeSecretKey', value: 'sk_live_replace_me' },
        { key: 'hubspotToken', value: 'pat-na1-replace_me' },
        { key: 'slackWebhookUrl', value: 'https://hooks.slack.com/services/T000/B000/XXX' },
        { key: 'slackChannel', value: '#revenue-alerts' },
      ],
      context: {
        source: 'stripe-checkout',
      },
      steps: [
        {
          id: 'start',
          name: 'Start',
          type: STEP_TYPE.INITIAL,
          trigger: TRIGGER_TYPE.MANUAL,
          config: {
            description: 'Triggered when a Stripe checkout completes',
            sampleInput:
              '{"paymentIntentId":"pi_3Qx8Ab2eZvKYlo2C","customerEmail":"alice@acme.io","firstName":"Alice","lastName":"Carter","amount":299}',
          },
        },
        {
          id: 'verify-stripe',
          name: 'Verify Stripe Payment',
          type: STEP_TYPE.TASK,
          task: 'http.request',
          httpConfig: {
            verb: 'GET',
            endpoint: 'https://api.stripe.com/v1/payment_intents/{{step.paymentIntentId}}',
            headers: {
              Authorization: 'Bearer {{config.stripeSecretKey}}',
            },
            failOnErrorStatus: true,
          },
          maxRetries: 2,
          retryDelayMs: 500,
          setContext: {
            paymentStatus: '$.body.status',
            paidAmount: '$.body.amount',
          },
        },
        {
          id: 'crm-notify-fork',
          name: 'CRM & Slack Fan-out',
          type: STEP_TYPE.FORK,
          failFast: true,
        },
        {
          id: 'upsert-hubspot',
          name: 'Create HubSpot Contact',
          type: STEP_TYPE.TASK,
          task: 'http.request',
          httpConfig: {
            verb: 'POST',
            endpoint: 'https://api.hubapi.com/crm/v3/objects/contacts',
            headers: {
              Authorization: 'Bearer {{config.hubspotToken}}',
              'Content-Type': 'application/json',
            },
            body: JSON.stringify(
              {
                properties: {
                  email: '{{step.body.receipt_email}}',
                  lifecyclestage: 'customer',
                  last_payment_source: '{{ctx.source}}',
                },
              },
              null,
              2,
            ),
            failOnErrorStatus: true,
          },
          maxRetries: 2,
          retryDelayMs: 500,
        },
        {
          id: 'notify-slack',
          name: 'Post Slack Deal Alert',
          type: STEP_TYPE.TASK,
          task: 'notify.slack',
          config: {
            url: '{{config.slackWebhookUrl}}',
            channel: '{{config.slackChannel}}',
            title: 'New Stripe Payment Captured',
            message: 'Payment status: {{ctx.paymentStatus}} (amount: {{ctx.paidAmount}})',
          },
        },
        {
          id: 'sync-join',
          name: 'Join Sync',
          type: STEP_TYPE.JOIN,
          joinMode: 'ALL',
        },
        {
          id: 'end',
          name: 'Done',
          type: STEP_TYPE.FINAL,
        },
      ],
      transitions: [
        { from: 'start', to: 'verify-stripe' },
        { from: 'verify-stripe', to: 'crm-notify-fork' },
        { from: 'crm-notify-fork', to: 'upsert-hubspot' },
        { from: 'crm-notify-fork', to: 'notify-slack' },
        { from: 'upsert-hubspot', to: 'sync-join' },
        { from: 'notify-slack', to: 'sync-join' },
        { from: 'sync-join', to: 'end' },
      ],
    },
  },
  {
    id: 'tpl-incident-jira-teams',
    name: 'Incident Triage → Jira Issue & Microsoft Teams Escalation',
    category: 'DevOps & Incident',
    summary:
      'Monitors Incident entity changes, routes critical severity alerts to create a Jira issue and notify Microsoft Teams, or logs non-critical events.',
    integrations: ['GitHub', 'Jira', 'Microsoft Teams'],
    sampleRunInput:
      '{"incidentId":"INC-4021","title":"Checkout API 503 spike","severity":"critical","repo":"org/checkout-api","owner":"sre-oncall"}',
    definition: {
      id: 'incident-jira-teams',
      name: 'Incident Triage to Jira & Teams',
      version: '1.0',
      description:
        'Evaluates incident severity, creates a Jira ticket for critical incidents, and escalates in Microsoft Teams.',
      startStepId: 'start',
      config: [
        { key: 'jiraBaseUrl', value: 'https://your-domain.atlassian.net' },
        { key: 'jiraAuthBasic', value: 'base64(email:api_token)' },
        { key: 'jiraProjectKey', value: 'OPS' },
        { key: 'teamsWebhookUrl', value: 'https://outlook.office.com/webhook/replace_me' },
      ],
      context: {
        environment: 'production',
        escalated: false,
      },
      steps: [
        {
          id: 'start',
          name: 'On Incident Change',
          type: STEP_TYPE.INITIAL,
          trigger: TRIGGER_TYPE.ENTITY_CHANGE,
          config: {
            entityName: 'Incident',
            events: ['create', 'update'],
            filter: "severity != 'low'",
          },
        },
        {
          id: 'normalize-incident',
          name: 'Normalize Incident',
          type: STEP_TYPE.TASK,
          task: 'json.map',
          config: {
            mapping: {
              incidentId: '$.incidentId',
              title: '$.title',
              severity: '$.severity',
              repo: '$.repo',
              env: 'ctx.environment',
              project: 'config.jiraProjectKey',
            },
          },
          setContext: {
            incidentId: '$.incidentId',
            severity: '$.severity',
          },
        },
        {
          id: 'create-jira',
          name: 'Create Jira Issue',
          type: STEP_TYPE.TASK,
          task: 'http.request',
          httpConfig: {
            verb: 'POST',
            endpoint: '{{config.jiraBaseUrl}}/rest/api/3/issue',
            headers: {
              Authorization: 'Basic {{config.jiraAuthBasic}}',
              'Content-Type': 'application/json',
            },
            body: JSON.stringify(
              {
                fields: {
                  project: { key: '{{config.jiraProjectKey}}' },
                  summary: '[{{ctx.environment}}] {{step.title}} ({{step.incidentId}})',
                  issuetype: { name: 'Bug' },
                },
              },
              null,
              2,
            ),
            failOnErrorStatus: true,
          },
          setContext: {
            escalated: true,
            jiraKey: '$.body.key',
          },
        },
        {
          id: 'teams-escalate',
          name: 'Teams Critical Alert',
          type: STEP_TYPE.TASK,
          task: 'notify.teams',
          config: {
            url: '{{config.teamsWebhookUrl}}',
            title: 'CRITICAL Incident {{ctx.incidentId}} ({{ctx.jiraKey}})',
            message: 'Escalated in {{ctx.environment}}. Severity: {{ctx.severity}}.',
            themeColor: 'DC2626',
          },
        },
        {
          id: 'teams-info',
          name: 'Teams Standard Update',
          type: STEP_TYPE.TASK,
          task: 'notify.teams',
          config: {
            url: '{{config.teamsWebhookUrl}}',
            title: 'Incident Logged: {{ctx.incidentId}}',
            message: 'Non-critical incident in {{ctx.environment}} ({{ctx.severity}}).',
            themeColor: '0284C7',
          },
        },
        {
          id: 'end',
          name: 'Done',
          type: STEP_TYPE.FINAL,
        },
      ],
      transitions: [
        { from: 'start', to: 'normalize-incident' },
        { from: 'normalize-incident', to: 'create-jira', condition: "severity == 'critical'" },
        { from: 'normalize-incident', to: 'teams-info', isDefault: true },
        { from: 'create-jira', to: 'teams-escalate' },
        { from: 'teams-escalate', to: 'end' },
        { from: 'teams-info', to: 'end' },
      ],
    },
  },
  {
    id: 'tpl-shopify-shippo-smtp',
    name: 'Shopify Order → Shippo Label, SendGrid SMTP Receipt & Slack',
    category: 'E-Commerce',
    summary:
      'Fetches Shopify order details, creates a Shippo shipping label and sends an HTML SMTP receipt in parallel, then posts a Slack confirmation.',
    integrations: ['Shopify', 'Shippo', 'SendGrid SMTP', 'Slack'],
    sampleRunInput:
      '{"orderId":"820982911946154508","customerName":"Jordan Lee","customerEmail":"jordan@example.com","total":"189.50"}',
    definition: {
      id: 'shopify-shippo-smtp',
      name: 'Shopify Fulfillment Pipeline',
      version: '1.0',
      description:
        'Automates Shopify order lookup, parallel Shippo label creation + SMTP email confirmation, and Slack notification.',
      startStepId: 'start',
      config: [
        { key: 'shopifyDomain', value: 'my-store.myshopify.com' },
        { key: 'shopifyAccessToken', value: 'shpat_replace_me' },
        { key: 'shippoToken', value: 'shippo_live_replace_me' },
        { key: 'smtpHost', value: 'smtp.sendgrid.net' },
        { key: 'smtpUser', value: 'apikey' },
        { key: 'smtpPassword', value: 'SG.replace_me' },
        { key: 'senderEmail', value: 'orders@my-store.com' },
        { key: 'slackWebhookUrl', value: 'https://hooks.slack.com/services/T000/B000/XXX' },
      ],
      context: {
        fulfillmentCenter: 'US-EAST',
      },
      steps: [
        {
          id: 'start',
          name: 'On Order Paid',
          type: STEP_TYPE.INITIAL,
          trigger: TRIGGER_TYPE.ENTITY_CHANGE,
          config: {
            entityName: 'Order',
            events: ['create'],
            filter: '',
          },
          setContext: {
            customerName: '$.customerName',
            customerEmail: '$.customerEmail',
            orderId: '$.orderId',
          },
        },
        {
          id: 'fetch-shopify',
          name: 'Fetch Shopify Order',
          type: STEP_TYPE.TASK,
          task: 'http.request',
          httpConfig: {
            verb: 'GET',
            endpoint: 'https://{{config.shopifyDomain}}/admin/api/2025-01/orders/{{step.orderId}}.json',
            headers: {
              'X-Shopify-Access-Token': '{{config.shopifyAccessToken}}',
            },
            failOnErrorStatus: true,
          },
        },
        {
          id: 'fulfill-fork',
          name: 'Shipping & Receipt Fork',
          type: STEP_TYPE.FORK,
          failFast: true,
        },
        {
          id: 'create-shippo',
          name: 'Create Shippo Shipment',
          type: STEP_TYPE.TASK,
          task: 'http.request',
          httpConfig: {
            verb: 'POST',
            endpoint: 'https://api.goshippo.com/transactions/',
            headers: {
              Authorization: 'ShippoToken {{config.shippoToken}}',
              'Content-Type': 'application/json',
            },
            body: JSON.stringify(
              {
                rate: '{{step.body.order.shipping_rate_id}}',
                label_file_type: 'PDF',
                async: false,
                metadata: 'Order {{ctx.orderId}} ({{ctx.fulfillmentCenter}})',
              },
              null,
              2,
            ),
            failOnErrorStatus: true,
          },
          setContext: {
            trackingNumber: '$.body.tracking_number',
          },
        },
        {
          id: 'send-receipt',
          name: 'Send SMTP Receipt',
          type: STEP_TYPE.TASK,
          task: 'smtp.send',
          smtpConfig: {
            host: '{{config.smtpHost}}',
            port: 587,
            user: '{{config.smtpUser}}',
            password: '{{config.smtpPassword}}',
            useTls: false,
            from: '{{config.senderEmail}}',
            to: ['{{ctx.customerEmail}}'],
            subject: 'Order {{ctx.orderId}} Confirmed',
            body: '<h1>Thanks {{ctx.customerName}}!</h1><p>Your order <strong>{{ctx.orderId}}</strong> is being prepared at {{ctx.fulfillmentCenter}}.</p>',
            contentType: 'text/html',
          },
        },
        {
          id: 'fulfill-join',
          name: 'Fulfillment Join',
          type: STEP_TYPE.JOIN,
          joinMode: 'ALL',
        },
        {
          id: 'slack-summary',
          name: 'Notify Warehouse Slack',
          type: STEP_TYPE.TASK,
          task: 'notify.slack',
          config: {
            url: '{{config.slackWebhookUrl}}',
            title: 'Order {{ctx.orderId}} Fulfilled',
            message: 'Tracking: {{ctx.trackingNumber}} | Facility: {{ctx.fulfillmentCenter}}',
          },
        },
        {
          id: 'end',
          name: 'Done',
          type: STEP_TYPE.FINAL,
        },
      ],
      transitions: [
        { from: 'start', to: 'fetch-shopify' },
        { from: 'fetch-shopify', to: 'fulfill-fork' },
        { from: 'fulfill-fork', to: 'create-shippo' },
        { from: 'fulfill-fork', to: 'send-receipt' },
        { from: 'create-shippo', to: 'fulfill-join' },
        { from: 'send-receipt', to: 'fulfill-join' },
        { from: 'fulfill-join', to: 'slack-summary' },
        { from: 'slack-summary', to: 'end' },
      ],
    },
  },
  {
    id: 'tpl-clearbit-salesforce-webhook',
    name: 'Inbound Signup → Clearbit Enrichment, Salesforce Lead & Webhook',
    category: 'Sales & Enrichment',
    summary:
      'Enriches a new signup via Clearbit Person/Company API, creates a Salesforce Lead sObject, and emits an audit event to a downstream webhook.',
    integrations: ['Clearbit', 'Salesforce', 'Webhook'],
    sampleRunInput: '{"email":"maya@example.io","firstName":"Maya","lastName":"Lin","company":"Example Corp"}',
    definition: {
      id: 'clearbit-salesforce-webhook',
      name: 'Clearbit to Salesforce Lead',
      version: '1.0',
      description: 'Enriches inbound signups via Clearbit, creates a Salesforce Lead, and fires an audit webhook.',
      startStepId: 'start',
      config: [
        { key: 'clearbitApiKey', value: 'sk_clearbit_replace_me' },
        { key: 'salesforceInstanceUrl', value: 'https://your-org.my.salesforce.com' },
        { key: 'salesforceBearerToken', value: 'sf_access_token_replace_me' },
        { key: 'auditWebhookUrl', value: 'https://webhook.site/replace_me' },
      ],
      context: {
        leadSource: 'inbound-signup',
      },
      steps: [
        {
          id: 'start',
          name: 'Start',
          type: STEP_TYPE.INITIAL,
          trigger: TRIGGER_TYPE.MANUAL,
          config: {
            description: 'Receives inbound lead signup JSON payload',
            sampleInput: '{"email":"maya@example.io","firstName":"Maya","lastName":"Lin","company":"Example Corp"}',
          },
          setContext: {
            leadEmail: '$.email',
            lastName: '$.lastName',
            companyName: '$.company',
          },
        },
        {
          id: 'enrich-clearbit',
          name: 'Clearbit Enrich',
          type: STEP_TYPE.TASK,
          task: 'http.request',
          httpConfig: {
            verb: 'GET',
            endpoint: 'https://person.clearbit.com/v2/combined/find?email={{step.email}}',
            headers: {
              Authorization: 'Bearer {{config.clearbitApiKey}}',
            },
            failOnErrorStatus: false,
          },
          setContext: {
            enrichedRole: '$.body.person.employment.title',
          },
        },
        {
          id: 'create-sf-lead',
          name: 'Create Salesforce Lead',
          type: STEP_TYPE.TASK,
          task: 'http.request',
          httpConfig: {
            verb: 'POST',
            endpoint: '{{config.salesforceInstanceUrl}}/services/data/v61.0/sobjects/Lead',
            headers: {
              Authorization: 'Bearer {{config.salesforceBearerToken}}',
              'Content-Type': 'application/json',
            },
            body: JSON.stringify(
              {
                Email: '{{ctx.leadEmail}}',
                LastName: '{{ctx.lastName}}',
                Company: '{{ctx.companyName}}',
                Title: '{{ctx.enrichedRole}}',
                LeadSource: '{{ctx.leadSource}}',
              },
              null,
              2,
            ),
            failOnErrorStatus: true,
          },
          setContext: {
            salesforceLeadId: '$.body.id',
          },
        },
        {
          id: 'audit-webhook',
          name: 'Emit Audit Webhook',
          type: STEP_TYPE.TASK,
          task: 'notify.webhook',
          config: {
            url: '{{config.auditWebhookUrl}}',
            payload: {
              event: 'lead.created',
              leadId: '{{ctx.salesforceLeadId}}',
              email: '{{ctx.leadEmail}}',
              source: '{{ctx.leadSource}}',
            },
          },
        },
        {
          id: 'end',
          name: 'Done',
          type: STEP_TYPE.FINAL,
        },
      ],
      transitions: [
        { from: 'start', to: 'enrich-clearbit' },
        { from: 'enrich-clearbit', to: 'create-sf-lead' },
        { from: 'create-sf-lead', to: 'audit-webhook' },
        { from: 'audit-webhook', to: 'end' },
      ],
    },
  },
  {
    id: 'tpl-datadog-digest-smtp-slack',
    name: 'Scheduled Datadog SLO Digest → HTML Email & Slack Summary',
    category: 'Monitoring & Reporting',
    summary:
      'Runs on a weekday cron schedule, queries Datadog SLO metrics, renders an HTML digest via Template, and fans out to Email and Slack.',
    integrations: ['Datadog', 'SMTP', 'Slack'],
    sampleRunInput: '{"serviceTag":"service:checkout"}',
    definition: {
      id: 'datadog-digest-smtp-slack',
      name: 'Scheduled Datadog SLO Digest',
      version: '1.0',
      description:
        'Pulls Datadog SLO status on a weekday morning schedule, formats an HTML report, and delivers it via SMTP and Slack.',
      startStepId: 'start',
      config: [
        { key: 'datadogSite', value: 'api.datadoghq.com' },
        { key: 'datadogApiKey', value: 'dd_api_key_replace_me' },
        { key: 'datadogAppKey', value: 'dd_app_key_replace_me' },
        { key: 'smtpHost', value: 'smtp.example.com' },
        { key: 'smtpFrom', value: 'sre-reports@example.com' },
        { key: 'reportRecipients', value: 'eng-leads@example.com' },
        { key: 'slackWebhookUrl', value: 'https://hooks.slack.com/services/T000/B000/XXX' },
      ],
      context: {
        reportWindow: '24h',
      },
      steps: [
        {
          id: 'start',
          name: 'Weekday 08:00 UTC',
          type: STEP_TYPE.INITIAL,
          trigger: TRIGGER_TYPE.TIME,
          config: {
            scheduleMode: 'cron',
            cron: '0 8 * * 1-5',
            timezone: 'UTC',
            enabled: true,
          },
        },
        {
          id: 'query-datadog',
          name: 'Query Datadog SLOs',
          type: STEP_TYPE.TASK,
          task: 'http.request',
          httpConfig: {
            verb: 'GET',
            endpoint: 'https://{{config.datadogSite}}/api/v1/slo?tags_query={{step.serviceTag}}',
            headers: {
              'DD-API-KEY': '{{config.datadogApiKey}}',
              'DD-APPLICATION-KEY': '{{config.datadogAppKey}}',
            },
            failOnErrorStatus: true,
          },
          timeoutMs: 10000,
        },
        {
          id: 'render-digest',
          name: 'Render HTML Digest',
          type: STEP_TYPE.TASK,
          task: 'template.render',
          config: {
            format: 'html',
            outputField: 'htmlReport',
            template:
              '<h2>Datadog SLO Digest ({{ctx.reportWindow}})</h2><p>HTTP Status: {{.Input.statusCode}}</p><pre>{{.Input.body}}</pre>',
          },
          setContext: {
            digestHtml: '$.htmlReport',
          },
        },
        {
          id: 'deliver-fork',
          name: 'Deliver Digest Fork',
          type: STEP_TYPE.FORK,
          failFast: false,
        },
        {
          id: 'email-digest',
          name: 'Email SLO Digest',
          type: STEP_TYPE.TASK,
          task: 'smtp.send',
          smtpConfig: {
            host: '{{config.smtpHost}}',
            port: 587,
            from: '{{config.smtpFrom}}',
            to: ['{{config.reportRecipients}}'],
            subject: 'Daily Datadog SLO Digest ({{ctx.reportWindow}})',
            body: '{{ctx.digestHtml}}',
            contentType: 'text/html',
          },
        },
        {
          id: 'slack-digest',
          name: 'Post Slack Digest',
          type: STEP_TYPE.TASK,
          task: 'notify.slack',
          config: {
            url: '{{config.slackWebhookUrl}}',
            title: 'Datadog SLO Digest ({{ctx.reportWindow}})',
            message: 'Daily SLO digest delivered to {{config.reportRecipients}}.',
          },
        },
        {
          id: 'deliver-join',
          name: 'Delivery Join',
          type: STEP_TYPE.JOIN,
          joinMode: 'ALL',
        },
        {
          id: 'end',
          name: 'Done',
          type: STEP_TYPE.FINAL,
        },
      ],
      transitions: [
        { from: 'start', to: 'query-datadog' },
        { from: 'query-datadog', to: 'render-digest' },
        { from: 'render-digest', to: 'deliver-fork' },
        { from: 'deliver-fork', to: 'email-digest' },
        { from: 'deliver-fork', to: 'slack-digest' },
        { from: 'email-digest', to: 'deliver-join' },
        { from: 'slack-digest', to: 'deliver-join' },
        { from: 'deliver-join', to: 'end' },
      ],
    },
  },
  {
    id: 'tpl-pagerduty-twilio-oncall',
    name: 'Critical Service Alert → PagerDuty & Twilio SMS On-Call',
    category: 'Alerting & On-Call',
    summary:
      'Dispatches a PagerDuty Events v2 incident and a Twilio SMS page in parallel, continuing immediately when either channel succeeds (Join ANY).',
    integrations: ['PagerDuty', 'Twilio'],
    sampleRunInput:
      '{"service":"payments-gateway","summary":"High error rate > 5%","severity":"critical","onCallPhone":"+15550100999"}',
    definition: {
      id: 'pagerduty-twilio-oncall',
      name: 'PagerDuty & Twilio On-Call Page',
      version: '1.0',
      description:
        'Pages on-call engineers via PagerDuty and Twilio SMS simultaneously using ANY-join semantics for high-availability alerting.',
      startStepId: 'start',
      config: [
        { key: 'pagerdutyRoutingKey', value: 'pd_routing_key_replace_me' },
        { key: 'twilioAccountSid', value: 'ACxxxxxxxxxxxxxxxxxxxxxxxxxxxx' },
        { key: 'twilioAuthBasic', value: 'base64(ACsid:auth_token)' },
        { key: 'twilioFromNumber', value: '+15550001111' },
      ],
      context: {
        region: 'us-east-1',
      },
      steps: [
        {
          id: 'start',
          name: 'Start',
          type: STEP_TYPE.INITIAL,
          trigger: TRIGGER_TYPE.MANUAL,
          config: {
            description: 'Triggered on critical service health failure',
            sampleInput:
              '{"service":"payments-gateway","summary":"High error rate > 5%","severity":"critical","onCallPhone":"+15550100999"}',
          },
        },
        {
          id: 'page-fork',
          name: 'Multi-Channel Page',
          type: STEP_TYPE.FORK,
          failFast: false,
        },
        {
          id: 'trigger-pagerduty',
          name: 'Trigger PagerDuty',
          type: STEP_TYPE.TASK,
          task: 'http.request',
          httpConfig: {
            verb: 'POST',
            endpoint: 'https://events.pagerduty.com/v2/enqueue',
            headers: {
              'Content-Type': 'application/json',
            },
            body: JSON.stringify(
              {
                routing_key: '{{config.pagerdutyRoutingKey}}',
                event_action: 'trigger',
                payload: {
                  summary: '[{{ctx.region}}] {{step.service}}: {{step.summary}}',
                  source: '{{step.service}}',
                  severity: '{{step.severity}}',
                },
              },
              null,
              2,
            ),
            failOnErrorStatus: true,
          },
        },
        {
          id: 'send-twilio-sms',
          name: 'Send Twilio SMS',
          type: STEP_TYPE.TASK,
          task: 'http.request',
          httpConfig: {
            verb: 'POST',
            endpoint: 'https://api.twilio.com/2010-04-01/Accounts/{{config.twilioAccountSid}}/Messages.json',
            headers: {
              Authorization: 'Basic {{config.twilioAuthBasic}}',
              'Content-Type': 'application/x-www-form-urlencoded',
            },
            body: 'To={{step.onCallPhone}}&From={{config.twilioFromNumber}}&Body=[{{ctx.region}}] ALERT {{step.service}}: {{step.summary}}',
            failOnErrorStatus: true,
          },
        },
        {
          id: 'first-ack-join',
          name: 'First Ack Join',
          type: STEP_TYPE.JOIN,
          joinMode: 'ANY',
        },
        {
          id: 'format-result',
          name: 'Format Page Result',
          type: STEP_TYPE.TASK,
          task: 'json.map',
          config: {
            mapping: {
              paged: true,
              region: 'ctx.region',
              channelResponses: '$',
            },
          },
        },
        {
          id: 'end',
          name: 'Done',
          type: STEP_TYPE.FINAL,
        },
      ],
      transitions: [
        { from: 'start', to: 'page-fork' },
        { from: 'page-fork', to: 'trigger-pagerduty' },
        { from: 'page-fork', to: 'send-twilio-sms' },
        { from: 'trigger-pagerduty', to: 'first-ack-join' },
        { from: 'send-twilio-sms', to: 'first-ack-join' },
        { from: 'first-ack-join', to: 'format-result' },
        { from: 'format-result', to: 'end' },
      ],
    },
  },
];
