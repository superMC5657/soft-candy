# 管理后台 API 端到端验证（本地开发用，依赖 8080 的 mock 后端）
# 用法：pwsh scripts/e2e-admin.ps1
$ErrorActionPreference = 'Stop'
$base = 'http://localhost:8080'
function Json($method, $url, $body = $null, $token = $null) {
    $headers = @{}
    if ($token) { $headers.Authorization = "Bearer $token" }
    $params = @{ Method = $method; Uri = $url; Headers = $headers; SkipHttpErrorCheck = $true }
    if ($body) {
        $params.Body = ($body | ConvertTo-Json -Depth 5 -Compress)
        $params.ContentType = 'application/json'
    }
    return Invoke-RestMethod @params
}

# 1. 管理端登录（错误密码应 401，正确凭据应拿 token）
$bad = Json 'POST' "$base/api/v1/admin/login" @{ password = 'wrong'; code = '000000' }
Write-Host "1a. 错误凭据: error=$($bad.error) (期望 INVALID_CREDENTIALS)"
$code = (go run ./scripts/totcp JBSWY3DPEHPK3PXP).Trim()
$login = Json 'POST' "$base/api/v1/admin/login" @{ password = 'devpassword'; code = $code }
$tok = $login.token
Write-Host "1b. 登录成功: token 长度=$($tok.Length)"

# 2. 为产品生成 Ed25519 授权等级（前置就绪：订单等级由下单请求指定，无默认等级兜底）
$level = Json 'POST' "$base/api/v1/admin/apps/sujiya/license-levels/generate" @{
    name = 'pro'; label = '专业版'; features = @('pro', 'ocr')
} $tok
Write-Host "2. 生成授权等级: name=$($level.name) id=$($level.id)"

# 3. 前台下单（指定授权等级）并模拟支付，造一笔 paid 订单
$created = Json 'POST' "$base/api/v1/orders" @{ appSlug = 'sujiya'; email = 'admin-test@example.com'; level = 'pro' }
$paid = Json 'POST' "$base/api/v1/mock/pay/$($created.orderNo)"
Write-Host "3. 下单+模拟支付: $($paid.orderNo) status=$($paid.status) cdk=$($paid.cdk)"

# 4. 无令牌访问管理接口应 401
$noauth = Json 'GET' "$base/api/v1/admin/orders"
Write-Host "4. 无令牌访问: error=$($noauth.error) (期望 UNAUTHORIZED)"

# 5. 订单列表（含刚支付的订单）
$orders = Json 'GET' "$base/api/v1/admin/orders?status=paid" $null $tok
Write-Host "5. 订单列表: total=$($orders.total) 首单=$($orders.orders[0].orderNo) cdk=$($orders.orders[0].cdk)"

# 6. 补发卡密（旧码作废、新码返回）
$re = Json 'POST' "$base/api/v1/admin/orders/$($created.orderNo)/reissue-cdk" @{} $tok
Write-Host "6. 补发: 新码=$($re.cdk) (应与旧码 $($paid.cdk) 不同: $($re.cdk -ne $paid.cdk))"

# 7. 验证激活 + 在线续验
$act = Json 'POST' "$base/api/v1/apps/sujiya/activate" @{
    code = $re.cdk; deviceId = 'e2e-device-00000001'; level = 'pro'
}
Write-Host "7.1 客户端激活: app=$($act.appSlug) level=$($act.level) token 长度=$($act.license.Length)"
$ver = Json 'POST' "$base/api/v1/apps/sujiya/verify" @{
    deviceId = 'e2e-device-00000001'; email = 'admin-test@example.com'; license = $act.license
}
Write-Host "7.2 在线续验: valid=$($ver.valid) token 长度=$($ver.license.Length)"

# 8. 新增产品 + 编辑上下架
$new = Json 'POST' "$base/api/v1/admin/apps" @{
    slug = 'demoapp'; name = '演示应用'; category = '效率工具'
    tagline = '用于测试的演示产品'; description = '这是一个测试产品。'
    price = 9.9; downloadUrl = 'https://example.com/demo.exe'; onSale = $true
    features = @(@{ title = '功能一'; text = '描述一' }, @{ title = '功能二'; text = '描述二' })
} $tok
Write-Host "8a. 新增产品: slug=$($new.slug)"
$off = Json 'PUT' "$base/api/v1/admin/apps/demoapp" @{
    slug = 'demoapp'; name = '演示应用'; category = '效率工具'
    tagline = '用于测试的演示产品'; description = '这是一个测试产品。'
    price = 9.9; downloadUrl = 'https://example.com/demo.exe'; onSale = $false
    features = @(@{ title = '功能一'; text = '描述一' }, @{ title = '功能二'; text = '描述二' })
} $tok
$public = Json 'GET' "$base/api/v1/apps"
$slugs = $public | ForEach-Object slug
Write-Host "8b. 下架后前台列表: slugs=$($slugs -join ',') (不含 demoapp: $($slugs -notcontains 'demoapp'))"

# 7. 版本发布 + 公开检查更新接口
$ver = Json 'POST' "$base/api/v1/admin/apps/sujiya/versions" @{
    version = '1.2.10'; sourceType = 'github'; downloadUrl = 'https://github.com/soft-candy/sujiya/releases/download/1.2.10/setup.exe'
    notes = '修复若干问题'; forceUpdate = $false
} $tok
Json 'POST' "$base/api/v1/admin/apps/sujiya/versions" @{
    version = '1.1.0'; sourceType = 'oss_cdn'; downloadUrl = 'https://cdn.example.com/sujiya/1.1.0/setup.exe'
} $tok | Out-Null
$latest = Json 'GET' "$base/api/v1/apps/sujiya/latest"
Write-Host "9. 版本发布: 发布=$($ver.version) source=$($ver.sourceType) latest=$($latest.version) latest-source=$($latest.sourceType) (期望 1.2.10/github)"

# 8. 一键退款（mock 渠道：退款+作废 CDK+置 refunded）
$refund = Json 'POST' "$base/api/v1/admin/orders/$($created.orderNo)/refund" @{} $tok
$after = Json 'GET' "$base/api/v1/orders/$($created.orderNo)"
Write-Host "10. 退款: status=$($refund.status) 前台查询 status=$($after.status) cdk 已隐藏=$($null -eq $after.cdk -or $after.cdk -eq '')"

Write-Host '全部步骤完成'
