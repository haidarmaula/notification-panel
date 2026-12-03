<?php

declare(strict_types=1);

require $argv[1];

use App\Services\HelloMobileIssuer;

$app = '01234567-89ab-cdef-0123-456789abcdef';
$issuer = new HelloMobileIssuer(
    $app,
    'kai-staging',
    'kai-mobile',
    'hello-mobile-kai-staging',
    'hello_mobile_installation',
    'kai-origin',
    'hello-origin-kai-staging',
    base64_encode(random_bytes(SODIUM_CRYPTO_SIGN_SEEDBYTES)),
    base64_encode(random_bytes(SODIUM_CRYPTO_SIGN_SEEDBYTES)),
);

try {
    $issuer->issueForVerifiedEnrollment('22222222-2222-2222-2222-222222222222', 'kai-user-a');
    throw new RuntimeException('Issuer accepted an unconfigured app.');
} catch (InvalidArgumentException) {
    // The request may choose only the issuer's configured app.
}

echo json_encode([
    'keys' => $issuer->verificationKeys(),
    'account_a' => $issuer->issueForVerifiedEnrollment($app, 'kai-user-a'),
    'account_b' => $issuer->issueForVerifiedEnrollment($app, 'kai-user-b'),
    'refresh' => $issuer->issueForAuthenticatedSubject($app, 'kai-user-a'),
], JSON_THROW_ON_ERROR), PHP_EOL;
