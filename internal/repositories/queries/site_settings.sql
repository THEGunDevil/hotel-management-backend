-- name: GetSettings :one
SELECT * FROM settings WHERE id = 1;

-- name: UpdateSettings :one
UPDATE settings
SET hotel_name      = $1,
    phone           = $2,
    whatsapp        = $3,
    email           = $4,
    address         = $5,
    map_url         = $6,
    check_in_time   = $7,
    check_out_time  = $8,
    policies        = $9,
    footer_text     = $10,
    hero_title      = $11,
    hero_subtitle   = $12,
    tagline         = $13,
    location_label  = $14,
    facebook_url    = $15,
    instagram_url   = $16,
    admin_name      = $17,
    admin_email                = $18,
    deposit_percent            = $19,
    deposit_enabled            = $20,
    phone_verification_enabled = $21,
    sms_sender_id              = $22,
    show_language_toggle       = $23,
    updated_at                 = NOW()
WHERE id = 1
RETURNING *;

-- name: SetSmsDeliveryError :exec
UPDATE settings
SET sms_last_error    = $1,
    sms_last_error_at = NOW()
WHERE id = 1;

-- name: ClearSmsDeliveryError :exec
UPDATE settings
SET sms_last_error    = '',
    sms_last_error_at = NULL
WHERE id = 1;
