# Staging push notification flow

`A` staff access · `E` mobile enrollment · `B` campaign preparation · `S` scheduled sends · `R` queued recovery · `D` FCM submission · `C` device receipts · `U` delivery updates. Dotted lines mark enrollment or recovery paths.

The infrastructure boxes use violet for nginx, amber for PostgreSQL, slate for Kafka, and rose for Google services. The dashed outline marks the staging VM.

```mermaid
flowchart TB
    Staff["Staff browser<br/>Office network or VPN"]
    Operator["Staging operator"]
    Mobile["Android app<br/>Approved staging test devices"]
    Consumer["External consumer<br/>If configured"]

    subgraph VM["Staging VM"]
        subgraph Gateway["nginx · two HTTPS virtual hosts"]
            StaffHost["Private staff gateway"]
            MobileHost["Public mobile gateway"]
        end

        BFF["Dashboard and Go BFF<br/>Static assets and browser sessions"]
        API["Backend API"]
        Issuer["Mobile enrollment issuer<br/>When activated"]
        Scheduler["Scheduler"]
        Admission["Worker · admission_only"]
        Prepare["Shared preparation code"]
        Delivery["Worker · delivery_only"]

        subgraph PG["PostgreSQL"]
            Campaigns[("Campaigns, schedules and installations")]
            SendOutbox[("Send outbox")]
            Ledger[("Delivery ledger")]
            UpdateOutbox[("Delivery-update outbox")]
        end

        subgraph Kafka["Kafka"]
            SendTopic["Send requests"]
            UpdateTopic["Delivery updates"]
        end
    end

    subgraph Google["External Google services"]
        OAuth["Google OAuth"]
        FCM["Firebase Cloud Messaging"]
    end

    Staff -->|"A1 · Open dashboard"| StaffHost
    StaffHost -->|"A2 · Route dashboard and /bff/"| BFF
    BFF -->|"A3 · Call API with server-side credentials"| API
    StaffHost -->|"A4 · Route /api/v1/ directly"| API
    API <-->|"A5 · Read or write authorized data"| Campaigns

    Operator -.->|"E1 · Generate pairing link via control socket"| Issuer
    Operator -.->|"E2 · Provide one-use link or QR"| Mobile
    Mobile -.->|"E3 · Redeem pairing and request origin proof"| MobileHost
    MobileHost -.->|"E4 · Route /v1/session and /v1/origin"| Issuer
    Mobile -->|"E5 · Manage installation · C2 · Report receipt"| MobileHost
    MobileHost -->|"E6 / C3 · Route /api/v1/ to API via mTLS"| API
    StaffHost -.->|"E7 · Same issuer routes when enabled"| Issuer

    API -->|"B1 · Commit immediate acceptance and outbox together"| SendOutbox
    SendOutbox -->|"B2 · Read pending send requests"| Scheduler
    Scheduler -->|"B3 · Publish send request"| SendTopic
    SendTopic -->|"B4 · Consume and verify send source"| Admission
    Admission -->|"B5 · Prepare campaign"| Prepare
    Prepare -->|"B6 · Commit audience and per-device intents together"| Ledger
    Campaigns -->|"S1 · Find due schedules"| Scheduler
    Scheduler -->|"S2 · Commit promotion and outbox together"| SendOutbox
    Campaigns -.->|"R1 · Find eligible queued campaigns"| Scheduler
    Scheduler -.->|"R2 · Run shared preparation"| Prepare

    Ledger -->|"D1 · Claim eligible app work"| Delivery
    Delivery <-->|"D2–D3 · Request and receive access token when needed"| OAuth
    Delivery -->|"D4 · Submit push request"| FCM
    FCM -->|"D5 · Return submission result"| Delivery
    Delivery -->|"D6 · Record provider result"| Ledger
    Delivery -->|"D7 · Enqueue changed status in same transaction"| UpdateOutbox

    FCM -->|"C1 · Deliver push asynchronously"| Mobile
    API -->|"C4 · Store authorized DELIVERED or OPENED receipt"| Ledger
    API -->|"C5 · Enqueue changed status in same transaction"| UpdateOutbox

    UpdateOutbox -->|"U1 · Read pending updates in a separate loop"| Delivery
    Delivery -->|"U2 · Publish versioned delivery update"| UpdateTopic
    UpdateTopic -->|"U3 · Consume delivery updates"| Consumer

    classDef participant fill:#dbeafe,stroke:#1d4ed8,color:#172554
    classDef serving fill:#ede9fe,stroke:#6d28d9,color:#2e1065
    classDef process fill:#ccfbf1,stroke:#0f766e,color:#042f2e
    classDef data fill:#fef3c7,stroke:#a16207,color:#451a03
    classDef broker fill:#e2e8f0,stroke:#475569,color:#0f172a
    classDef provider fill:#ffe4e6,stroke:#be123c,color:#4c0519
    class Staff,Operator,Mobile,Consumer participant
    class StaffHost,MobileHost,BFF,API,Issuer serving
    class Scheduler,Admission,Prepare,Delivery process
    class Campaigns,SendOutbox,Ledger,UpdateOutbox data
    class SendTopic,UpdateTopic broker
    class OAuth,FCM provider
    style VM fill:#f8fafc,stroke:#64748b,stroke-width:2px,stroke-dasharray:8 5,color:#0f172a
    style Gateway fill:#f5f3ff,stroke:#6d28d9,stroke-width:2px,color:#2e1065
    style PG fill:#fffbeb,stroke:#a16207,stroke-width:2px,color:#451a03
    style Kafka fill:#f1f5f9,stroke:#475569,stroke-width:2px,color:#0f172a
    style Google fill:#fff1f2,stroke:#be123c,stroke-width:2px,color:#4c0519
```

- Gateway and BFF calls to the API use mTLS. The BFF keeps the API key and staff tokens server-side. The public hostname and trusted TLS depend on staging infrastructure, and the issuer requires separate activation. [Dashboard runbook](../runbooks/staging-dashboard.md) · [Staging gateway and enrollment](../../deploy/staging/README.md#two-host-gateway-split-public-mobile-api--internal-staff)
- Schedule promotion, send-outbox publication, and queued recovery run independently. Recovery can prepare work before Kafka admission consumes the event. The scheduler also cleans up expired replay claims. Admission and delivery are modes of the same worker executable. [Scheduler runtime](../../internal/scheduler/runtime.go) · [Runtime map](../architecture.md#runtime-map)
- FCM acceptance is recorded as `SENT` unless a device observation already established a later state. The receipt may arrive before provider-result persistence. Receipt ingestion requires explicit application policy. [Delivery and receipt semantics](../notification-journey.md#6-finalization-and-update-publication-are-not-receipts)
