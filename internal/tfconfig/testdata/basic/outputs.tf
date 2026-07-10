output "instance_ip" {
  value       = aws_eip.ip["a"].public_ip
  description = "public IP"
}

output "dns_name" {
  value = module.dns.fqdn
}

# Not graphable: skipped without diagnostics.
terraform {
  required_version = ">= 1.0"
}

provider "aws" {
  region = var.region
}
