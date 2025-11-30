import * as cdk from 'aws-cdk-lib';
import { Construct } from 'constructs';
import * as lambda from 'aws-cdk-lib/aws-lambda';
import * as apigw from 'aws-cdk-lib/aws-apigateway';
import * as path from 'path';
import * as iam from 'aws-cdk-lib/aws-iam';

export class TradeStack extends cdk.Stack {
    constructor(scope: Construct, id: string, props?: cdk.StackProps) {
        super(scope, id, props);

        const binKeyParam = new cdk.CfnParameter(this, 'BinKeyParamName', {
            type: 'String',
            description: 'SSM parameter name for Binance API key',
        });

        const binSecretParam = new cdk.CfnParameter(this, 'BinSecretParamName', {
            type: 'String',
            description: 'SSM parameter name for Binance API secret',
        });

        const webhookTokenParam = new cdk.CfnParameter(this, 'WebhookTokenParamName', {
            type: 'String',
            description: 'SSM parameter name for API secret',
        });

        if (!binKeyParam.valueAsString || !binSecretParam.valueAsString || !webhookTokenParam.valueAsString) {
            throw new Error('SSM parameter names must be provided BinKeyParamName , BinSecretParamName, and WebhookTokenParamName');
        }


        // Simple Lambda function and API Gateway. Build `lambda-asset/bootstrap`
        // (Linux static) before deploying.
        const assetPath = path.join(__dirname, '..', 'lambda-asset');
        const fn = new lambda.Function(this, 'TradeFunction', {
            runtime: lambda.Runtime.PROVIDED_AL2023,
            handler: 'bootstrap',
            code: lambda.Code.fromAsset(assetPath),
            timeout: cdk.Duration.seconds(15),
            environment: {
                BINANCE_API_KEY_SSM: binKeyParam.valueAsString,
                BINANCE_API_SECRET_SSM: binSecretParam.valueAsString,
                WEBHOOK_TOKEN_SSM: webhookTokenParam.valueAsString,
            }
        });

        fn.addToRolePolicy(new iam.PolicyStatement({
            effect: iam.Effect.ALLOW,
            actions: ['ssm:GetParameter', 'ssm:GetParameters'],
            resources: [
                cdk.Fn.sub('arn:${AWS::Partition}:ssm:${AWS::Region}:${AWS::AccountId}:parameter/${ParamName}', { ParamName: binKeyParam.valueAsString }),
                cdk.Fn.sub('arn:${AWS::Partition}:ssm:${AWS::Region}:${AWS::AccountId}:parameter/${ParamName}', { ParamName: binSecretParam.valueAsString }),
                cdk.Fn.sub('arn:${AWS::Partition}:ssm:${AWS::Region}:${AWS::AccountId}:parameter/${ParamName}', { ParamName: webhookTokenParam.valueAsString })
            ],
        }));


        // API Gateway REST API with /webhook POST
        const api = new apigw.LambdaRestApi(this, 'WebhookApi', {
            handler: fn,
            proxy: false,
            defaultCorsPreflightOptions: {
                allowOrigins: apigw.Cors.ALL_ORIGINS,
                allowMethods: apigw.Cors.ALL_METHODS,
            }
        });
        const webhook = api.root.addResource('webhook');
        webhook.addMethod('POST');

        const ipCondition = [
            "52.89.214.238/32",
            "34.212.75.30/32",
            "54.218.53.128/32",
            "52.32.178.7/32",
            "82.149.77.38/24",
        ];

        const ipPolicy = new iam.PolicyStatement({
            effect: iam.Effect.ALLOW,
            principals: [new iam.AnyPrincipal()],
            actions: ["execute-api:Invoke"],
            resources: ["*"]
        });

        ipPolicy.addCondition("IpAddress", {
            "aws:SourceIp": ipCondition,
        });

        api.addToResourcePolicy(ipPolicy);

        new cdk.CfnOutput(this, 'WebhookUrl', { value: api.urlForPath('/webhook') });
    }
}
