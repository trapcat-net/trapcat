<?php
// Runs trapcat.php against a real Trapcat. Called by web_test.go.
require __DIR__ . '/trapcat.php';
[, $address, $token] = $argv;

function check(string $what, $got, $want): void
{
    if ($got !== $want) {
        echo "FAILED $what: got " . var_export($got, true) . ', want ' . var_export($want, true) . "\n";
        exit(1);
    }
    echo "ok    $what\n";
}

$t = new Trapcat($token, $address);
check('an honest user', $t->check('203.0.113.1', 'Ann', 5), ['allowed' => true, 'action' => 'allow', 'code' => '', 'wait' => 0]);
check('a ban', $t->ban('203.0.113.7', 'Tom & "Jerry" ë', 77, "spam\nand more", 7, 'Admin'), true);
$r = $t->check('198.51.100.9', 'Somebody', 77);
check('the same account from another IP', [$r['allowed'], $r['action'], strlen($r['code'])], [false, 'block', 7]);
check('only the IP', $t->check('203.0.113.7', 'Ann')['action'], 'flag');
check('a name that is not text', $t->check('203.0.113.2', "\xff\0" . str_repeat('x', 5000))['action'], 'allow');
check('a wrong IP', $t->check('nonsense')['action'], 'unknown');
check('a wrong token', (new Trapcat('wrong', $address))->check('203.0.113.7', 'Tom', 77), ['allowed' => true, 'action' => 'unknown', 'code' => '', 'wait' => 0]);
$start = microtime(true);
$down = new Trapcat($token, '127.0.0.1:1');
check('without Trapcat', [$down->check('203.0.113.7', 'Tom', 77)['action'], $down->ban('203.0.113.7')], ['unknown', false]);
check('and quickly', microtime(true) - $start < 6, true);

function ip(string $from, string $header, array $proxies): string
{
    $_SERVER['REMOTE_ADDR'] = $from;
    $_SERVER['HTTP_X_FORWARDED_FOR'] = $header;
    return Trapcat::visitorIp($proxies);
}
check('no proxy', ip('203.0.113.7', '1.1.1.1', []), '203.0.113.7');
check('a visitor who lies', ip('10.0.0.2', '1.1.1.1, 203.0.113.7', ['10.0.0.0/8']), '203.0.113.7');
check('two proxies', ip('127.0.0.1', '1.1.1.1, 2001:db8::7, 172.16.5.1', ['127.0.0.1', '172.16.0.0/12']), '2001:db8::7');
check('not my proxy', ip('172.32.0.1', '1.1.1.1', ['172.16.0.0/12']), '172.32.0.1');
check('IPv6 proxy', ip('2001:db8:1::5', '203.0.113.7', ['2001:db8::/33']), '203.0.113.7');
check('an empty header', ip('10.0.0.2', '', ['10.0.0.0/8']), '10.0.0.2');
check('nonsense in the header', ip('10.0.0.2', '203.0.113.7, x', ['10.0.0.0/8']), '10.0.0.2');
echo "everything works\n";
