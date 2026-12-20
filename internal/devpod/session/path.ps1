$toolsFirst = @(__TOOLS_FIRST__)
$pathFirst = @(__PATH_FIRST__)
# The pinned folders before every path_first folder, so an updated or an account's own harness never wins over them.
$env:PATH = (@($toolsFirst) + @($pathFirst) + @($env:PATH) | Where-Object { $_ }) -join ';'
