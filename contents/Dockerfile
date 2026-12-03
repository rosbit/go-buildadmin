# 单二进制发布镜像（对齐 go-yeast-admin 的 scratch 方案）。
# 二进制需 CGO_ENABLED=0 GOOS=linux GOARCH=amd64 静态编译（timetzdata 已内嵌时区）。
#
# CA 根证书不打进镜像（构建期 apk 需联网，离线/国内环境不稳）：
# 由 docker-compose 把宿主 /etc/ssl/certs 只读挂进来，供 internal/mail 的 SMTP/TLS
# 证书链校验使用。若不用邮件功能，可不挂载。
FROM scratch
ADD ./bin/go-buildadmin /bin/go-buildadmin
ENTRYPOINT ["/bin/go-buildadmin"]
CMD ["config.yaml"]
